// Package output renders operational results and owns terminal confirmation input.
package output

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// Terminal carries out a request on the streams of one invocation.
//   - Input: the source of confirmation answers
//   - Output: the destination for results
//   - Errors: the destination for failures and confirmation prompts
//   - JSON: whether to write JSON instead of plain text
type Terminal struct {
	Input  io.Reader
	Output io.Writer
	Errors io.Writer
	JSON   bool
}

// Execute carries out the request through saferm.Run and writes its result.
// When the operation needs confirmation, Execute prompts for it, then either
// reruns the request as confirmed for the item of the question or writes a
// cancellation notice. When the item changed while the question was open, the
// confirmed request changes nothing, and Execute returns ErrFileChanged with
// the item's path. It writes a result that accompanies an error and returns
// that error.
//
// Execute returns ErrCommandUnfinished, with no other error, when the written
// result already says why the command did not finish: the confirmation was
// declined or left unanswered, or the delete or move that the command asked
// for was saved pending. The command's own action is the first action of its
// result.
func (terminal Terminal) Execute(ctx context.Context, request *saferm.Request) error {
	result, err := saferm.Run(ctx, request)
	if errors.Is(err, errs.ErrConfirmation) && result.Confirmation != nil {
		approved, confirmErr := terminal.confirm(ctx, *result.Confirmation)
		if confirmErr != nil {
			return confirmErr
		}

		if !approved {
			return terminal.report(request.Command, &saferm.Result{Notice: appstrings.Text("notice.canceled")}, errs.ErrCommandUnfinished)
		}

		confirmedRequest := *request
		confirmedRequest.Confirmed, confirmedRequest.ConfirmedOccupant = true, result.Confirmation.Occupant

		result, err = saferm.Run(ctx, &confirmedRequest)
		if errors.Is(err, errs.ErrConfirmation) && result.Confirmation != nil {
			return fmt.Errorf("%q: %w", result.Confirmation.Path, errs.ErrFileChanged)
		}
	}

	isCreation := request.Command == saferm.Delete || request.Command == saferm.Move
	if err == nil && isCreation && len(result.Actions) > 0 && result.Actions[0].Status == store.Pending {
		err = errs.ErrCommandUnfinished
	}

	return terminal.report(request.Command, &result, err)
}

// ListActions carries out a list request through saferm.Run and writes the actions
// that match it. As text, it writes pending matches first and then the most
// recent of the other matches, each group oldest first, and never more
// matches than a positive limit. When matches are left out, a closing line
// gives the number written and the number of matches. As JSON, it writes
// every match,
// oldest first, unless the limit is positive; then it writes the most recent
// matches, newest first, up to the limit. A limit of zero leaves no match out.
func (terminal Terminal) ListActions(ctx context.Context, request *saferm.Request, limit int) error {
	result, err := saferm.Run(ctx, request)
	if err != nil {
		return err
	}

	matchCount := len(result.Actions)

	switch {
	case !terminal.JSON:
		result.Actions = selectActions(result.Actions, limit)
	case limit > 0:
		slices.Reverse(result.Actions)
		result.Actions = result.Actions[:min(limit, matchCount)]
	}

	if err := render(terminal.Output, terminal.JSON, saferm.List, &result); err != nil || terminal.JSON || len(result.Actions) == matchCount {
		return err
	}

	return renderTemplate(terminal.Output, "omitted", fmt.Sprintf(appstrings.Text("list.omitted"), len(result.Actions), matchCount))
}

// selectActions returns the actions that a text list shows, out of the
// matches in creation order: the pending matches, then the other matches,
// each group oldest first. A positive limit bounds the two groups together.
// The most recent pending matches fill it first, and the most recent of the
// other matches fill the room that is left. A limit of zero leaves no match
// out.
func selectActions(matches []store.Action, limit int) []store.Action {
	pendingActions, otherActions := make([]store.Action, 0, len(matches)), make([]store.Action, 0, len(matches))

	for matchIndex := range matches {
		if matches[matchIndex].Status == store.Pending {
			pendingActions = append(pendingActions, matches[matchIndex])
		} else {
			otherActions = append(otherActions, matches[matchIndex])
		}
	}

	if limit > 0 {
		pendingActions = pendingActions[max(len(pendingActions)-limit, 0):]
		otherActions = otherActions[max(len(otherActions)-(limit-len(pendingActions)), 0):]
	}

	return append(pendingActions, otherActions...)
}

// Failure writes the error to the Errors stream, as a JSON object when JSON is
// set. The text is the error's literal form, which shows each quoted path with
// the path's own characters, and it names once a path that an operating system
// error repeats.
func (terminal Terminal) Failure(err error) error {
	diagnostic := errs.Unescape(dedupePaths(err.Error(), err))
	if terminal.JSON {
		return writeJSON(terminal.Errors, struct {
			Error string `json:"error"`
		}{diagnostic})
	}

	return renderTemplate(terminal.Errors, "failure", diagnostic)
}

// dedupePaths returns the diagnostic with each path named once. An
// operating system error beneath the cause names the path of its failed call.
// Where the diagnostic quotes that path on the same line before the error, the
// text of the error gives way to its reason alone. An operating system error
// whose path the line does not quote stays whole, and so does every other
// cause, including each cause of a joined error.
func dedupePaths(diagnostic string, cause error) string {
	var branching interface{ Unwrap() []error }
	if errors.As(cause, &branching) {
		for _, branch := range branching.Unwrap() {
			diagnostic = dedupePaths(diagnostic, branch)
		}

		return diagnostic
	}

	var pathErr *fs.PathError
	if !errors.As(cause, &pathErr) {
		return diagnostic
	}

	systemText := pathErr.Error()

	textStart := strings.Index(diagnostic, systemText)
	if textStart < 0 {
		return diagnostic
	}

	if lineStart := strings.LastIndexByte(diagnostic[:textStart], '\n') + 1; !strings.Contains(diagnostic[lineStart:textStart], strconv.Quote(pathErr.Path)) {
		return diagnostic
	}

	return diagnostic[:textStart] + pathErr.Err.Error() + diagnostic[textStart+len(systemText):]
}

// Version writes the version and a newline to the Output stream, or a JSON
// object that holds the version when JSON is set.
func (terminal Terminal) Version(version string) error {
	if terminal.JSON {
		return writeJSON(terminal.Output, struct {
			Version string `json:"version"`
		}{version})
	}

	if _, err := fmt.Fprintln(terminal.Output, version); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
	}

	return nil
}

// report writes the result to the Output stream and returns the error that
// came with it, joined with any failure to write. It writes nothing for a nil
// result and for an error whose result is empty. A failure to write replaces
// ErrCommandUnfinished, because the result then explains nothing.
func (terminal Terminal) report(command string, result *saferm.Result, resultErr error) error {
	if result == nil || (resultErr != nil && result.Actions == nil && result.Config == nil && result.Removed == nil && result.Problems == nil && result.Notice == "") {
		return resultErr
	}

	writeErr := render(terminal.Output, terminal.JSON, command, result)
	if writeErr != nil && errors.Is(resultErr, errs.ErrCommandUnfinished) {
		return writeErr
	}

	return errors.Join(resultErr, writeErr)
}

// confirm writes the confirmation's prompt to the Errors stream, reads one line
// from Input, and reports whether that line confirms. The line confirms when it
// is y or yes in any letter case, or when it is empty and the confirmation
// defaults to yes. Input that ends before a full line does not confirm. The
// JSON prompt holds the question's text, path, default, and action IDs, and
// leaves out the observation of the occupant.
func (terminal Terminal) confirm(ctx context.Context, confirmation saferm.Confirmation) (bool, error) {
	prompt, err := RenderString(confirmation.Prompt, confirmation)
	if err != nil {
		return false, err
	}

	hintKey := "prompt.defaultNoHint"
	if confirmation.DefaultYes {
		hintKey = "prompt.defaultYesHint"
	}

	prompt += " " + appstrings.Text(hintKey)

	if terminal.JSON {
		confirmation.Prompt, confirmation.Occupant = prompt, nil
		err = writeJSON(terminal.Errors, confirmation)
	} else {
		_, err = fmt.Fprintln(terminal.Errors, prompt)
	}

	if err != nil {
		return false, fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
	}

	answers := make(chan answer, 1)
	go readAnswer(terminal.Input, answers)

	select {
	case <-ctx.Done():
		return false, fmt.Errorf("%w: %w", errs.ErrOperationCanceled, ctx.Err())
	case response := <-answers:
		if errors.Is(response.err, io.EOF) {
			return false, nil
		}

		if response.err != nil {
			return false, fmt.Errorf("%w: %w", errs.ErrInputRead, response.err)
		}

		input := strings.TrimSpace(response.text)

		return (input == "" && confirmation.DefaultYes) || strings.EqualFold(input, "y") || strings.EqualFold(input, "yes"), nil
	}
}

// answer is one line read from the confirmation input, with the error that
// ended the read, if any.
type answer struct {
	text string
	err  error
}

// readAnswer reads one line from the reader and sends it on the channel with
// any read error.
func readAnswer(reader io.Reader, answers chan<- answer) {
	response, err := bufio.NewReader(reader).ReadString('\n')
	answers <- answer{text: response, err: err}
}
