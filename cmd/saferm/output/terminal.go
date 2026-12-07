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

// Execute runs the request and reports its result to the terminal.
//   - If the request needs confirmation, Execute prompts on the error stream and
//     reads from the input stream. On approval it retries with the observed
//     occupant. If confirmation is required again, Execute returns ErrFileChanged.
//   - It writes the result, including partial results on failure. After reporting
//     a declined or unanswered prompt, or a newly pending delete or move, it
//     returns ErrCommandUnfinished.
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

// ListActions writes the actions matching the request to the output stream.
//   - In text, it lists pending matches first and orders each group oldest first.
//     A positive limit selects the newest pending matches first, then the newest
//     remaining matches. If it omits any matches, it reports the shown and total counts.
//   - In JSON, it lists all matches oldest first unless a positive limit selects
//     the newest matches. It writes those newest first.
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

// selectActions takes matches in creation order and returns pending matches first,
// oldest first within each group. A positive limit selects the newest pending actions
// first, then fills any remaining places with the newest other actions.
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

// Failure writes the diagnostic to the error stream, as plain text or a JSON error
// object. It displays quoted values literally and removes a repeated path from a system
// error when the same line already quotes that path.
func (terminal Terminal) Failure(err error) error {
	diagnostic := errs.Unescape(dedupePaths(err.Error(), err))
	if terminal.JSON {
		return writeJSON(terminal.Errors, struct {
			Error string `json:"error"`
		}{diagnostic})
	}

	return renderTemplate(terminal.Errors, "failure", diagnostic)
}

// dedupePaths returns the diagnostic with a path error reduced to its underlying reason
// if the same line already quotes its path. It applies this rule separately to each
// cause in a joined error.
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

// Version writes the program's name, a space, the version, and a newline to the
// Output stream. When JSON is set, it writes a JSON object that holds the version
// alone.
func (terminal Terminal) Version(program, version string) error {
	if terminal.JSON {
		return writeJSON(terminal.Output, struct {
			Version string `json:"version"`
		}{version})
	}

	if _, err := fmt.Fprintln(terminal.Output, program, version); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
	}

	return nil
}

// report writes an available result to the output stream and returns the operation
// error joined with any write error. If an unfinished command’s result cannot be
// written, it returns the write error alone.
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

// confirm writes the question to the error stream and waits for a complete input line
// or context cancellation. It accepts y or yes in any case, or a blank line when yes is
// the default. End of input before a newline declines the question.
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

// answer contains the result of reading a confirmation reply.
//   - text: input through the first newline or read error
//   - err: the error that ended the read, if any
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
