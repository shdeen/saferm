// Package saferm exposes SafeRM operations independently of their user interface.
package saferm

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/store"
)

// Commands name the operations that Run accepts.
//   - Delete: request a recoverable delete.
//   - Move: request a move to a destination path.
//   - List: look up actions by type and status.
//   - View: look up one action by ID.
//   - Dispose: approve or deny a pending action.
//   - Restore: return a deleted or moved item to its source path.
//   - Purge: permanently remove specified items from the trash directory.
//   - Cleanup: remove eligible action records from history.
//   - Config: read settings or install the default configuration.
const (
	Delete  = store.DeleteType
	Move    = store.MoveType
	List    = "list"
	View    = "view"
	Dispose = "dispose"
	Restore = "restore"
	Purge   = "purge"
	Cleanup = "cleanup"
	Config  = "config"
)

// Request supplies the command and inputs for one SafeRM operation.
//   - ExtraArguments: surplus positional arguments that invalidate the request.
//   - Command: the operation to run.
//   - Source: the path of the item to delete or move.
//   - Destination: the requested destination of a move.
//   - Reason: the reason to record for a delete or move.
//   - Requester: the optional name to record for the requester.
//   - Description: the optional description to record for the action.
//   - ID: the decimal action ID for view, dispose, or restore.
//   - IDs: the decimal action IDs for purge.
//   - Decision: approval or denial of a pending action.
//   - Type: the action type to list, or empty for all types.
//   - Status: the status name or code to list, or empty for all statuses.
//   - Force: whether to consent to replacement of an occupant without a prompt.
//   - Orphans: whether cleanup should include records with missing items.
//   - Default: whether config should return the embedded defaults.
//   - Setup: whether config should install the default configuration file.
//   - Reset: whether setup may replace an existing configuration file after confirmation.
//   - Confirmed: whether the caller agreed to the requested confirmation.
//   - ConfirmedOccupant: the observation of the occupant that the caller agreed to replace.
//   - CLI: whether the request came from the command line and is subject to cli-no-notify.
//   - Foreground: whether the caller will present a restore’s pending occupying delete itself.
type Request struct {
	ExtraArguments    []string
	Command           string
	Source            string
	Destination       string
	Reason            string
	Requester         string
	Description       string
	ID                string
	IDs               []string
	Decision          string
	Type              string
	Status            string
	Force             bool
	Orphans           bool
	Default           bool
	Setup             bool
	Reset             bool
	Confirmed         bool
	ConfirmedOccupant *filesystem.ObservedItem
	CLI               bool
	Foreground        bool
}

// Result holds the outcome of a request, including partial results when an
// operation fails. JSON and TypeScript lowercase the first letter of the
// listed Go field names, as in actions.
//   - Actions: the actions recorded, changed, attempted, or retrieved by the request.
//   - Config: the settings returned by a configuration request.
//   - Document: the embedded configuration document returned when defaults were requested.
//   - Notice: a message for the user.
//   - Removed: the IDs of records removed by cleanup.
//   - Problems: diagnostics for failed batch operations or unreadable directories during review.
//   - Confirmation: the question that requires an answer before the request can proceed.
type Result struct {
	Actions      []store.Action   `json:"actions,omitempty"`
	Config       *config.Settings `json:"config,omitempty"`
	Document     string           `json:"document,omitempty"`
	Notice       string           `json:"notice,omitempty"`
	Removed      []int64          `json:"removed,omitempty"`
	Problems     []string         `json:"problems,omitempty"`
	Confirmation *Confirmation    `json:"confirmation,omitempty"`
}

// consents reports whether the request forces replacement or confirms
// replacement of the supplied occupant based on a matching observation.
func (request *Request) consents(occupant *filesystem.ObservedItem) bool {
	return request.Force || (request.Confirmed && request.ConfirmedOccupant != nil && request.ConfirmedOccupant.Matches(occupant))
}

// mergeActions adds the supplied actions to the result, replacing an existing
// action with the same ID in its original position.
func (result *Result) mergeActions(actions []store.Action) {
	for incomingIndex := range actions {
		action := &actions[incomingIndex]
		actionIndex := -1

		for index := range result.Actions {
			if result.Actions[index].ID == action.ID {
				actionIndex = index

				break
			}
		}

		if actionIndex < 0 {
			result.Actions = append(result.Actions, *action)
		} else {
			result.Actions[actionIndex] = *action
		}
	}
}

// Confirmation describes the choice that the caller must make before continuing
// a request. JSON and TypeScript lowercase the first letter of the listed Go
// field names, as in moveID.
//   - Prompt: the question template, which can refer to Path, MoveID, or BlockerID.
//   - Path: the path involved in the decision.
//   - DefaultYes: whether an empty answer gives consent.
//   - MoveID: the ID of the move in a combined decision, or zero otherwise.
//   - BlockerID: the ID of that move’s occupying delete, or zero otherwise.
//   - Occupant: the item observed at a move or restore destination, for resubmission with consent to replace it.
type Confirmation struct {
	Prompt     string `json:"prompt"`
	Path       string `json:"path"`
	DefaultYes bool   `json:"defaultYes"`
	MoveID     int64  `json:"moveID,omitempty"`
	BlockerID  int64  `json:"blockerID,omitempty"`

	Occupant *filesystem.ObservedItem `json:"occupant,omitempty"`
}

// Run validates a request and returns the operation’s result, which may be
// partial on error. It loads settings and opens the history database for
// commands other than config. On ErrConfirmation, the result contains the
// confirmation question and, when a move or restore would replace an occupant,
// the observation to submit with consent.
func Run(ctx context.Context, request *Request) (result Result, resultErr error) {
	if request == nil {
		return Result{}, errs.ErrInputMissing
	}

	if err := request.validate(); err != nil {
		return Result{}, err
	}

	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("%w: %w", errs.ErrOperationCanceled, err)
	}

	if request.Command == Config && request.Default {
		return defaultConfig()
	}

	home, err := config.Home()
	if err != nil {
		return Result{}, err
	}

	if request.Command == Config {
		return configure(ctx, request, home)
	}

	settings, err := config.Load(home)
	if err != nil {
		return Result{}, err
	}

	history, err := store.Open(ctx, filepath.Join(home, config.Directory, config.Database))
	if err != nil {
		return Result{}, err
	}
	defer closeHistory(history, &resultErr)

	return runOperation(ctx, request, home, &settings, history)
}

// closeHistory closes the action history and joins its close error with the
// caller’s result error.
func closeHistory(history *store.History, resultErr *error) {
	*resultErr = errors.Join(*resultErr, history.Close())
}

// runOperation dispatches a validated non-configuration request using the
// supplied settings and history. It returns the operation’s result, including
// the current action when an in-progress claim prevents disposal or
// restoration.
func runOperation(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History) (Result, error) {
	switch request.Command {
	case Delete, Move:
		return createAction(ctx, request, home, settings, history, nil, false)
	case List:
		status, err := parseStatus(request.Status)
		if err != nil {
			return Result{}, err
		}

		actions, err := history.List(ctx, request.Type, status)

		return Result{Actions: actions}, err
	case Cleanup:
		return cleanup(ctx, request, home, settings, history)
	case Purge:
		return purge(ctx, request, home, settings, history)
	default:
		actionID, err := parseID(request.ID)
		if err != nil {
			return Result{}, err
		}

		action, err := history.Get(ctx, actionID)
		if err != nil {
			return Result{}, err
		}

		if request.Command == View {
			return Result{Actions: []store.Action{action}}, nil
		}

		if action.InProgress {
			return Result{Actions: []store.Action{action}}, fmt.Errorf("%d: %w", actionID, errs.ErrActionBusy)
		}

		if request.Command == Dispose {
			return decide(ctx, request, home, settings, history, &action)
		}

		return restore(ctx, request, home, settings, history, &action)
	}
}

// validate returns nil if the command and its arguments are valid. Otherwise it
// returns an error wrapping ErrInputMissing or ErrInputInvalid.
func (request *Request) validate() error {
	if len(request.ExtraArguments) > 0 {
		return fmt.Errorf("%q: %w", request.ExtraArguments, errs.ErrInputInvalid)
	}

	switch request.Command {
	case Delete, Move:
		return request.validateCreation()
	case List:
		return request.validateFilters()
	case View, Dispose, Restore:
		return request.validateDecision()
	case Purge:
		return validateIDs(request.IDs)
	case Config:
		if (request.Reset && !request.Setup) || (request.Default && (request.Setup || request.Reset)) {
			return fmt.Errorf("%q: %w", Config, errs.ErrInputInvalid)
		}
	case Cleanup:
	default:
		return fmt.Errorf("%q: %w", request.Command, errs.ErrInputInvalid)
	}

	return nil
}

// validateCreation returns nil when the request supplies a source, a reason,
// and a destination for a move. It returns an error wrapping ErrInputMissing
// for a blank required value.
func (request *Request) validateCreation() error {
	if err := requireInput("source", request.Source); err != nil {
		return err
	}

	if err := requireInput("reason", request.Reason); err != nil {
		return err
	}

	if request.Command == Move {
		return requireInput("destination", request.Destination)
	}

	return nil
}

// validateFilters returns nil for valid list filters or an error wrapping
// ErrInputInvalid for an unrecognized action type or status.
func (request *Request) validateFilters() error {
	if request.Type != "" && request.Type != Delete && request.Type != Move {
		return fmt.Errorf("%q: %w", request.Type, errs.ErrInputInvalid)
	}

	_, err := parseStatus(request.Status)

	return err
}

// validateDecision returns nil for a valid action ID and, for dispose, a
// decision of approve or deny. Missing or invalid values produce an error
// wrapping ErrInputMissing or ErrInputInvalid.
func (request *Request) validateDecision() error {
	if _, err := parseID(request.ID); err != nil {
		return err
	}

	if request.Command == Dispose {
		if err := requireInput("decision", request.Decision); err != nil {
			return err
		}

		if request.Decision != store.ApproveDecision && request.Decision != store.DenyDecision {
			return fmt.Errorf("%q: %w", request.Decision, errs.ErrInputInvalid)
		}
	}

	return nil
}

// validateIDs returns nil for a nonempty list of valid action IDs. It returns
// an error wrapping ErrInputMissing or ErrInputInvalid for an empty list or an
// invalid ID.
func validateIDs(ids []string) error {
	if len(ids) == 0 {
		return fmt.Errorf("%q: %w", "id", errs.ErrInputMissing)
	}

	for _, id := range ids {
		if _, err := parseID(id); err != nil {
			return err
		}
	}

	return nil
}

// requireInput returns nil for nonblank text or an error wrapping
// ErrInputMissing that names the missing input.
func requireInput(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%q: %w", name, errs.ErrInputMissing)
	}

	return nil
}

// parseID converts decimal text to an action ID. It returns ErrInputMissing
// for blank text and ErrInputInvalid for text that is not a positive integer.
func parseID(value string) (int64, error) {
	if err := requireInput("id", value); err != nil {
		return 0, err
	}

	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q: %w", value, errs.ErrInputInvalid)
	}

	return id, nil
}

// parseStatus converts a status name or a decimal status code to the status
// code. It returns zero, which stands for every status, for empty text.
func parseStatus(value string) (int, error) {
	if value == "" {
		return 0, nil
	}

	for status := store.Completed; status <= store.Failed; status++ {
		name := appstrings.Text("status." + strconv.Itoa(status))
		if value == name || value == strconv.Itoa(status) {
			return status, nil
		}
	}

	return 0, fmt.Errorf("%q: %w", value, errs.ErrInputInvalid)
}
