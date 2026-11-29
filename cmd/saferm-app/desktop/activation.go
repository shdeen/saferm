package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
	"github.com/urfave/cli/v3"
)

// Names of the options that name an activation on the GUI's command line.
const (
	optionReview   = "review"
	optionDecision = "decision"
	optionFailure  = "failure"
	optionResult   = "result"
)

// Activation is what a launch of the GUI asks the application to show.
//
// Note: the fields are listed by their Go names. The generated TypeScript
// bindings spell the same fields in a different letter case.
//   - ID: the action to reveal in the history list, or zero when the launch names none
//   - Decision: store.ApproveDecision or store.DenyDecision, when a notification's decision on the action needs the question in Result.Confirmation; empty otherwise
//   - Failure: the diagnostic of a notification's decision that already failed; empty otherwise
//   - Result: what the notification's decision returned: the question for a Decision, or the partial result that came with a Failure
type Activation struct {
	ID       int64         `json:"id"`
	Decision string        `json:"decision"`
	Failure  string        `json:"failure"`
	Result   saferm.Result `json:"result"`
}

// ParseActivation returns the activation that a command line of the GUI
// names. The command line starts with the program's name and has the form
// "--review <id> [--decision <approve|deny> | --failure <diagnostic>]
// [--result <JSON of a saferm.Result>]". It returns the empty activation for
// any other command line: one without a positive ID, with a decision that is
// neither approve nor deny, with both a decision and a failure, with a result
// that is no JSON document, or with a surplus argument.
func ParseActivation(commandLine []string) Activation {
	launchCommand := &cli.Command{
		Flags: []cli.Flag{
			&cli.Int64Flag{Name: optionReview, Config: cli.IntegerConfig{Base: 10}},
			&cli.StringFlag{Name: optionDecision},
			&cli.StringFlag{Name: optionFailure},
			&cli.StringFlag{Name: optionResult},
		},
		Action: acceptLaunch, HideHelp: true, Writer: io.Discard, ErrWriter: io.Discard,
	}

	if len(commandLine) == 0 || launchCommand.Run(context.Background(), commandLine) != nil || launchCommand.Args().Present() {
		return Activation{}
	}

	activation := Activation{ID: launchCommand.Int64(optionReview), Decision: launchCommand.String(optionDecision), Failure: launchCommand.String(optionFailure)}

	isDecision := activation.Decision == store.ApproveDecision || activation.Decision == store.DenyDecision
	if activation.ID <= 0 || (activation.Decision != "" && (!isDecision || activation.Failure != "")) {
		return Activation{}
	}

	if encodedResult := launchCommand.String(optionResult); encodedResult != "" {
		if err := json.Unmarshal([]byte(encodedResult), &activation.Result); err != nil {
			return Activation{}
		}
	}

	return activation
}

// acceptLaunch is the action of the command line that ParseActivation reads.
// It does nothing, because ParseActivation reads the parsed options itself.
func acceptLaunch(context.Context, *cli.Command) error { return nil }

// formatArguments returns the command-line arguments that name the activation, in
// the form that ParseActivation reads. The result is included only with a
// decision or a failure.
func (activation *Activation) formatArguments() ([]string, error) {
	arguments := []string{"--" + optionReview, strconv.FormatInt(activation.ID, 10)}
	if activation.Decision == "" && activation.Failure == "" {
		return arguments, nil
	}

	encodedResult, err := json.Marshal(activation.Result)
	if err != nil {
		return nil, fmt.Errorf("%d: %w: %w", activation.ID, errs.ErrApplicationLaunch, err)
	}

	if activation.Decision != "" {
		arguments = append(arguments, "--"+optionDecision+"="+activation.Decision)
	}

	if activation.Failure != "" {
		arguments = append(arguments, "--"+optionFailure+"="+activation.Failure)
	}

	return append(arguments, "--"+optionResult+"="+string(encodedResult)), nil
}

// Open starts the GUI executable that is packaged with the running SafeRM
// Notify, with the arguments that name the activation. A GUI that is already
// running receives them instead. It returns ErrInputInvalid for an activation
// without a positive ID.
func Open(activation *Activation) error {
	if activation.ID <= 0 {
		return fmt.Errorf("%d: %w", activation.ID, errs.ErrInputInvalid)
	}

	arguments, err := activation.formatArguments()
	if err != nil {
		return err
	}

	notifierExecutable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("%w: %w", errs.ErrApplicationLaunch, err)
	}

	guiDirectory := filepath.Dir(notifierExecutable)
	guiName := "saferm-app"

	switch runtime.GOOS {
	case "darwin":
		guiDirectory = filepath.Clean(filepath.Join(guiDirectory, "..", "..", "..", "..", "..", "MacOS"))
	case "windows":
		guiName += ".exe"
	}

	// #nosec G204 -- The executable is the installed GUI beside this SafeRM Notify executable; the arguments reach it without a shell.
	command := exec.Command(filepath.Join(guiDirectory, guiName), arguments...) //nolint:noctx // The independent GUI must outlive this SafeRM Notify process.

	if err = command.Start(); err != nil {
		return fmt.Errorf("%d: %w: %w", activation.ID, errs.ErrApplicationLaunch, err)
	}
	go waitProcess(command)

	return nil
}
