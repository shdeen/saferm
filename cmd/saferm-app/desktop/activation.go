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

// Launch options carry a review request to the desktop application.
//   - optionReview: the action ID to show
//   - optionDecision: the decision that needs confirmation
//   - optionFailure: the diagnostic from a failed decision
//   - optionResult: the JSON result accompanying a decision or failure
const (
	optionReview   = "review"
	optionDecision = "decision"
	optionFailure  = "failure"
	optionResult   = "result"
)

// Activation describes the action and any notification response that a desktop launch
// asks the GUI to show.
// The list uses Go field names. JSON and TypeScript use lower camel case,
// so ID becomes id.
//   - ID: the requested action ID, or zero for an ordinary launch
//   - Decision: the decision to confirm, if any
//   - Failure: the error message from a failed decision, if any
//   - Result: the operation result accompanying the decision or failure
type Activation struct {
	ID       int64         `json:"id"`
	Decision string        `json:"decision"`
	Failure  string        `json:"failure"`
	Result   saferm.Result `json:"result"`
}

// ParseActivation reads the program name, positive --review ID, and optional
// --decision, --failure, and --result arguments. It returns an empty activation for
// invalid input, including a decision other than approve or deny, a decision combined
// with a failure message, or a result that cannot be decoded.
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

// acceptLaunch accepts the parsed launch command and returns nil.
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

// Open starts the desktop executable packaged with SafeRM Notify, passing the supplied
// activation as launch arguments. It returns ErrInputInvalid for a nonpositive action
// ID or an error if the launch fails.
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
