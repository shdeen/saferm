package saferm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/notify"
	"github.com/shdeen/saferm/internal/review"
	"github.com/shdeen/saferm/internal/store"
)

// createAction prepares a delete or move and returns its actions, review
// warnings, and any error. It checks any required source observation before
// routing an occupied move to replaceMove, saving a protected action for
// review, or running the transfer. It requests notification for an ordinary
// pending action unless the caller will announce it.
func createAction(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, expectedSource *filesystem.ObservedItem, isUnannounced bool) (Result, error) {
	action, warnings, err := prepareAction(request, home, settings)
	if err != nil {
		return Result{}, err
	}

	if expectedSource != nil {
		if !expectedSource.Matches(action.ObservedSource) {
			return Result{}, fmt.Errorf("%q: %w", action.Source, errs.ErrFileChanged)
		}

		action.ObservedSource = expectedSource
	}

	isOccupied, err := inspectDestination(request, &action)
	if err != nil {
		return Result{}, err
	}

	if isOccupied {
		result, replaceErr := replaceMove(ctx, request, home, settings, history, &action)
		if action.ID == 0 {
			return result, replaceErr
		}

		// The move was saved, so its warnings and a malformed rule are reported.
		result.Problems = append(warnings, result.Problems...)

		return result, errors.Join(replaceErr, review.Validate(settings.RequireReview))
	}

	if action.ReviewRule != "" {
		if err := history.Create(ctx, &action); err != nil {
			return Result{}, err
		}

		if !isUnannounced {
			notifyPending(ctx, request, home, settings, action.ID)
		}

		return Result{Actions: []store.Action{action}, Problems: warnings}, review.Validate(settings.RequireReview)
	}

	return runRecordedAction(ctx, home, settings, history, &action)
}

// inspectDestination reports whether a move’s destination is occupied,
// returning false for a delete. It returns ErrFileChanged if a previously
// confirmed occupant is now missing.
func inspectDestination(request *Request, action *store.Action) (bool, error) {
	if request.Command != Move {
		return false, nil
	}

	isOccupied, err := filesystem.Exists(action.Destination)
	if err != nil {
		return false, err
	}

	if !isOccupied && request.ConfirmedOccupant != nil {
		return false, fmt.Errorf("%q: %w", request.ConfirmedOccupant.Path, errs.ErrFileChanged)
	}

	return isOccupied, nil
}

// replaceMove prepares the occupying delete and requests consent to replace the
// observed destination item. With consent, it marks the supplied move pending
// and attempts the occupying transfer when that delete requires no review. It
// returns the result from finishReplacement with any warnings from a recorded
// delete.
func replaceMove(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, moved *store.Action) (Result, error) {
	deleteRequest := Request{Command: Delete, Source: moved.Destination, Reason: moved.Reason, Requester: moved.Requester, Description: moved.Description}

	deleted, warnings, err := prepareAction(&deleteRequest, home, settings)
	if err != nil {
		return Result{}, err
	}

	if err := checkReplacementTrash(moved.Source, home, settings); err != nil {
		return Result{}, err
	}

	occupant, err := filesystem.ObserveItem(moved.Destination)
	if err != nil {
		return Result{}, err
	}

	if !request.consents(&occupant) {
		return Result{Confirmation: &Confirmation{Prompt: appstrings.Text("prompt.moveOverwrite"), Path: moved.Destination, Occupant: &occupant}}, errs.ErrConfirmation
	}

	deleted.ObservedSource, moved.Status = &occupant, store.Pending

	if deleted.ReviewRule == "" {
		err = transferItem(ctx, home, settings, &deleted)

		status := store.Completed
		if err != nil {
			status = store.Failed
		}

		deleted.Resolve(status, err)
	}

	result, err := finishReplacement(ctx, request, home, settings, history, moved, &deleted, err)
	if deleted.ID != 0 {
		// The occupying delete was saved, so its warnings belong in the result.
		result.Problems = append(result.Problems, warnings...)
	}

	return result, err
}

// checkReplacementTrash checks that moving the source would preserve the
// configured trash directory and the symbolic links used to reach it. It
// returns a path error for an invalid link chain.
func checkReplacementTrash(sourcePath, home string, settings *config.Settings) error {
	trashPath, err := settings.Trash(home)
	if err != nil {
		return err
	}

	if _, err := filepath.EvalSymlinks(trashPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%q: %w: %w", trashPath, errs.ErrPathResolve, err)
	}

	return checkTrashPath(sourcePath, trashPath, make(map[string]bool))
}

// checkTrashPath returns ErrFileOverlap if the source contains the trash path,
// one of its parents, or a symbolic link target needed to reach it. It marks
// each inspected path in the caller’s map.
func checkTrashPath(sourcePath, trashPath string, checkedPaths map[string]bool) error {
	if checkedPaths[trashPath] {
		return nil
	}

	checkedPaths[trashPath] = true

	resolvedPath, err := filesystem.Resolve(trashPath, "")
	if err != nil {
		return err
	}

	if filesystem.Contains(sourcePath, resolvedPath) {
		return fmt.Errorf("%q → %q: %w", sourcePath, trashPath, errs.ErrFileOverlap)
	}

	if parentPath := filepath.Dir(trashPath); parentPath != trashPath {
		if err := checkTrashPath(sourcePath, parentPath, checkedPaths); err != nil {
			return err
		}
	}

	pathInfo, err := os.Lstat(resolvedPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("%q: %w: %w", resolvedPath, errs.ErrPathResolve, err)
	}

	if pathInfo.Mode()&os.ModeSymlink == 0 {
		return nil
	}

	linkTarget, err := os.Readlink(resolvedPath)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", resolvedPath, errs.ErrPathResolve, err)
	}

	if !filepath.IsAbs(linkTarget) {
		linkTarget = filepath.Join(filepath.Dir(resolvedPath), linkTarget)
	}

	return checkTrashPath(sourcePath, linkTarget, checkedPaths)
}

// finishReplacement saves the supplied move and occupying delete as a linked
// pair and returns both in move-first order. After saving, it applies the
// delete’s outcome and requests notification for actions still pending. If
// saving fails after an attempted delete, the result includes that delete.
func finishReplacement(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, moved, deleted *store.Action, operationErr error) (Result, error) {
	recordContext := ctx
	if deleted.Status != store.Pending {
		recordContext = context.WithoutCancel(ctx)
	}

	if recordErr := history.CreatePair(recordContext, moved, deleted); recordErr != nil {
		if deleted.Status == store.Completed {
			recordErr = fmt.Errorf("%q: %w: %w", deleted.Source, errs.ErrDatabaseResult, recordErr)
		}

		var result Result
		if deleted.Status != store.Pending {
			result.Actions = []store.Action{*deleted}
		}

		return result, errors.Join(operationErr, recordErr)
	}

	result := Result{Actions: []store.Action{*moved, *deleted}}
	if deleted.Status == store.Pending {
		notifyPending(ctx, request, home, settings, deleted.ID)
	} else {
		dependents, dependentErr := applyBlockerOutcome(ctx, home, settings, history, deleted)
		result.mergeActions(dependents.Actions)

		operationErr = errors.Join(operationErr, dependentErr)
	}

	if result.Actions[0].Status == store.Pending {
		notifyPending(ctx, request, home, settings, moved.ID)
	}

	return result, operationErr
}

// notifyPending sends a pending action ID to SafeRM Notify unless the CLI
// notification setting suppresses it. It logs a warning on delivery failure.
func notifyPending(ctx context.Context, request *Request, home string, settings *config.Settings, actionID int64) {
	if request.CLI && settings.CLINoNotify != nil && *settings.CLINoNotify {
		return
	}

	if err := notify.Send(context.WithoutCancel(ctx), home, actionID); err != nil {
		slog.Warn(appstrings.Text("notification.delivery"), "operation", actionID, "error", err)
	}
}

// prepareAction resolves and checks a delete or move request and returns the
// proposed action, any review warnings, and any error. It records the source
// observation in the returned action and marks it pending if a review rule
// applies.
func prepareAction(request *Request, home string, settings *config.Settings) (store.Action, []string, error) {
	action := store.Action{Type: request.Command, Reason: request.Reason, Requester: request.Requester, Description: request.Description, Operation: request.Command}

	source, err := filesystem.Resolve(request.Source, home)
	if err != nil {
		return action, nil, err
	}

	action.Source = source

	destination, err := actionDestination(request, home, settings, &action)
	if err != nil {
		return action, nil, err
	}

	sourceInfo, err := filesystem.CheckTransfer(source, destination, request.Command == Move)
	if err != nil {
		return action, nil, err
	}

	databasePath, err := filesystem.Resolve(filepath.Join(home, config.Directory, config.Database), home)
	if err != nil {
		return action, nil, err
	}

	if filesystem.Contains(source, databasePath) {
		return action, nil, fmt.Errorf("%q: %w", source, errs.ErrFileOverlap)
	}

	if request.Command == Move {
		parentInfo, inspectErr := os.Stat(filepath.Dir(destination))
		if inspectErr != nil {
			return action, nil, fmt.Errorf("%q: %w: %w", destination, errs.ErrFileInspect, inspectErr)
		}

		if !parentInfo.IsDir() {
			return action, nil, fmt.Errorf("%q: %w", destination, errs.ErrInputInvalid)
		}
	}

	reviewRule, observedSource, warnings, err := reviewSource(settings, source, sourceInfo.IsDir(), home)
	if err != nil {
		return action, nil, err
	}

	action.ReviewRule, action.ObservedSource = reviewRule, observedSource
	if reviewRule != "" {
		action.Status = store.Pending
	}

	return action, warnings, nil
}

// reviewSource returns the first applicable review rule for the source,
// followed by an observation of the source and warnings about unreadable
// directories. An empty rule means that no rule requires review of the source.
func reviewSource(settings *config.Settings, source string, isDirectory bool, home string) (reviewRule string, observedSource *filesystem.ObservedItem, warnings []string, resultErr error) {
	reviewRule, unreadableDirectories := review.Match(settings.RequireReview, source, isDirectory, home)

	observed, err := filesystem.ObserveItem(source)
	if err != nil {
		return "", nil, nil, err
	}

	for _, directory := range unreadableDirectories {
		warnings = append(warnings, errs.Unescape(fmt.Sprintf(appstrings.Text("warning.unreadable"), directory)))
	}

	return reviewRule, &observed, warnings, nil
}

// actionDestination returns the resolved destination for a request whose source
// is already resolved. It sets the destination on the supplied move or assigns
// the trash directory and a new trash item name to the supplied delete.
func actionDestination(request *Request, home string, settings *config.Settings, action *store.Action) (string, error) {
	if request.Command == Move {
		destination, err := filesystem.Resolve(request.Destination, home)
		if err == nil {
			destination, err = filesystem.ResolveMove(action.Source, destination)
		}

		action.Destination = destination

		return destination, err
	}

	trashPath, err := settings.Trash(home)
	if err != nil {
		return "", err
	}

	action.TrashPath = trashPath

	action.TrashID = uuid.NewString()

	return filesystem.Resolve(filepath.Join(trashPath, action.TrashID), home)
}

// runRecordedAction calls transferItem for the supplied action and passes the
// transfer result to finishAction to update the action and return its outcome.
func runRecordedAction(ctx context.Context, home string, settings *config.Settings, history *store.History, action *store.Action) (Result, error) {
	err := transferItem(ctx, home, settings, action)

	return finishAction(ctx, history, action, store.Completed, err)
}

// transferItem moves the action’s source to its stored destination. For a
// delete, it creates the trash directory if needed.
func transferItem(ctx context.Context, home string, settings *config.Settings, action *store.Action) error {
	destination, err := storedDestination(action, home, settings)
	if err != nil {
		return err
	}

	if action.Type == Delete {
		if err := os.MkdirAll(filepath.Dir(destination), filesystem.PrivateDirectoryMode); err != nil {
			return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrFileTransfer, err)
		}
	}

	return filesystem.Transfer(ctx, action.Source, destination)
}

// storedDestination returns a move’s recorded destination or a delete’s trash
// item path under the currently configured trash directory. It returns
// ErrActionAmbiguous for an invalid trash item name.
func storedDestination(action *store.Action, home string, settings *config.Settings) (string, error) {
	if action.Type == Move {
		return action.Destination, nil
	}

	trashPath, err := settings.Trash(home)
	if err != nil {
		return "", err
	}

	if !filepath.IsLocal(action.TrashID) || filepath.Base(action.TrashID) != action.TrashID {
		return "", fmt.Errorf("%d: %w", action.ID, errs.ErrActionAmbiguous)
	}

	return filepath.Join(trashPath, action.TrashID), nil
}

// decide applies the requested decision to a pending action and returns the
// resulting actions and errors, including decisions on dependent actions. It
// delegates to decideBlocked when the move’s occupying delete is still pending.
func decide(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, action *store.Action) (Result, error) {
	if action.Status != store.Pending {
		return Result{}, fmt.Errorf("%d: %w", action.ID, errs.ErrActionResolved)
	}

	if action.BlockerID != 0 {
		blocker, err := history.Get(ctx, action.BlockerID)
		if err != nil && !errors.Is(err, errs.ErrActionMissing) {
			return Result{}, err
		}

		if err == nil && blocker.Status == store.Pending {
			return decideBlocked(ctx, request, home, settings, history, action, &blocker)
		}
	}

	result, decisionErr := decideAction(ctx, request.Decision, home, settings, history, action)
	dependents, dependentErr := applyBlockerOutcome(ctx, home, settings, history, action)
	result.mergeActions(dependents.Actions)

	return result, errors.Join(decisionErr, dependentErr)
}

// decideBlocked requests confirmation to apply one decision to a move and its
// pending occupying delete. Once confirmed, it decides the supplied delete
// first and, when necessary, approves the move after the delete completes. The
// result includes actions already decided if a later step fails.
func decideBlocked(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, moved, deleted *store.Action) (Result, error) {
	if !request.Confirmed {
		promptKey := "prompt.blockedApprove"
		if request.Decision == store.DenyDecision {
			promptKey = "prompt.blockedDeny"
		}

		return Result{Actions: []store.Action{*moved, *deleted}, Confirmation: &Confirmation{
			Prompt: appstrings.Text(promptKey), Path: deleted.Source, MoveID: moved.ID, BlockerID: deleted.ID,
		}}, errs.ErrConfirmation
	}

	result, decisionErr := decide(ctx, request, home, settings, history, deleted)
	if deleted.Status != store.Completed || request.Decision != store.ApproveDecision {
		return result, decisionErr
	}

	for index := range result.Actions {
		if result.Actions[index].ID == moved.ID {
			return result, decisionErr
		}
	}

	currentMove, err := history.Get(ctx, moved.ID)
	if err != nil {
		return result, errors.Join(decisionErr, err)
	}

	moveResult, err := decide(ctx, request, home, settings, history, &currentMove)
	result.mergeActions(moveResult.Actions)

	return result, errors.Join(decisionErr, err)
}

// decideAction claims the supplied pending action for approval or denial and
// returns the result of performing or denying it. Approval checks that the
// source can be transferred and still matches the saved observation. On a
// failed claim, it refreshes the supplied action from history if possible.
func decideAction(ctx context.Context, decision, home string, settings *config.Settings, history *store.History, action *store.Action) (Result, error) {
	if action.InProgress {
		return Result{Actions: []store.Action{*action}}, fmt.Errorf("%d: %w", action.ID, errs.ErrActionBusy)
	}

	var claimErr error

	if decision == store.ApproveDecision {
		destination, err := storedDestination(action, home, settings)
		if err != nil {
			return Result{Actions: []store.Action{*action}}, err
		}

		if _, err = filesystem.CheckTransfer(action.Source, destination, false); err != nil {
			return Result{Actions: []store.Action{*action}}, err
		}

		claimErr = history.ClaimUnchanged(ctx, action, action.Type, decision)
	} else {
		claimErr = history.Claim(ctx, action, action.Type, decision)
	}

	if claimErr != nil {
		currentAction, readErr := history.Get(ctx, action.ID)
		if readErr == nil {
			*action = currentAction
		}

		return Result{Actions: []store.Action{*action}}, errors.Join(claimErr, readErr)
	}

	if decision == store.DenyDecision {
		return finishAction(ctx, history, action, store.Denied, nil)
	}

	return runRecordedAction(ctx, home, settings, history, action)
}

// applyBlockerOutcome returns the decisions on pending actions that depended on
// a completed, denied, or failed action. It approves dependents of a completed
// action only if they require no separate review, and denies dependents of a
// denied or failed action. It continues after errors and returns them together.
func applyBlockerOutcome(ctx context.Context, home string, settings *config.Settings, history *store.History, blocker *store.Action) (Result, error) {
	var (
		result    Result
		resultErr error
	)

	visitedActionIDs := make(map[int64]bool)

	actionOutcomes := []store.Action{*blocker}
	for index := 0; index < len(actionOutcomes); index++ {
		blockerOutcome := actionOutcomes[index]
		if blockerOutcome.Status != store.Completed && blockerOutcome.Status != store.Denied && blockerOutcome.Status != store.Failed {
			continue
		}

		outcomeContext := ctx
		if blockerOutcome.Status == store.Denied || blockerOutcome.Status == store.Failed {
			// Denial is final bookkeeping after a decided blocker, not new filesystem work.
			outcomeContext = context.WithoutCancel(ctx)
		}

		dependents, err := history.PendingDependents(outcomeContext, blockerOutcome.ID)
		resultErr = errors.Join(resultErr, err)

		for dependentIndex := range dependents {
			dependent := &dependents[dependentIndex]
			if visitedActionIDs[dependent.ID] || (blockerOutcome.Status == store.Completed && dependent.ReviewRule != "") {
				continue
			}

			visitedActionIDs[dependent.ID] = true

			var dependentResult Result
			if blockerOutcome.Status == store.Completed {
				dependentResult, err = decideAction(ctx, store.ApproveDecision, home, settings, history, dependent)
			} else {
				dependentResult, err = denyBlocked(outcomeContext, history, dependent, &blockerOutcome)
			}

			result.mergeActions(dependentResult.Actions)

			resultErr = errors.Join(resultErr, err)

			actionOutcomes = append(actionOutcomes, dependentResult.Actions...)
		}
	}

	return result, resultErr
}

// denyBlocked records a denial and its blocker diagnostic in history and
// updates the supplied dependent action. It returns the dependent action and
// any error from claiming or recording it.
func denyBlocked(ctx context.Context, history *store.History, action, blocker *store.Action) (Result, error) {
	if err := history.Claim(ctx, action, action.Type, store.DenyDecision); err != nil {
		currentAction, readErr := history.Get(ctx, action.ID)
		if readErr == nil {
			*action = currentAction
		}

		return Result{Actions: []store.Action{*action}}, errors.Join(err, readErr)
	}

	diagnosticKey, blockerError := "diagnostic.blockerDenied", errs.ErrBlockerDenied
	if blocker.Status == store.Failed {
		diagnosticKey, blockerError = "diagnostic.blockerFailed", errs.ErrBlockerFailed
	}

	diagnostic := fmt.Errorf(appstrings.Text(diagnosticKey), blocker.ID, blockerError) //nolint:err113 // The catalog's %w wraps a static blocker sentinel.
	err := history.Finish(context.WithoutCancel(ctx), action, store.Denied, diagnostic)

	return Result{Actions: []store.Action{*action}}, err
}

// restore returns a completed or failed action’s item to its original path and
// records the outcome in the supplied action and history. If a completed
// action’s original path is occupied, it requires consent and calls
// deleteOccupant before claiming the restore. The result includes any recorded
// occupying delete, even if the restore later fails.
func restore(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, action *store.Action) (Result, error) {
	destination, occupied, err := checkRestore(home, settings, action)
	if err != nil {
		return Result{}, err
	}

	if !occupied && request.ConfirmedOccupant != nil {
		return Result{}, fmt.Errorf("%q: %w", request.ConfirmedOccupant.Path, errs.ErrFileChanged)
	}

	var result Result

	if occupied {
		occupant, observeErr := filesystem.ObserveItem(action.Source)
		if observeErr != nil {
			return Result{}, observeErr
		}

		if !request.consents(&occupant) {
			return Result{Actions: []store.Action{*action}, Confirmation: &Confirmation{Prompt: appstrings.Text("prompt.restoreOverwrite"), Path: action.Source, Occupant: &occupant}}, errs.ErrConfirmation
		}

		result, err = deleteOccupant(ctx, request, home, settings, history, action, destination, &occupant)
		if err != nil {
			return result, err
		}
	}

	if err := history.Claim(ctx, action, Restore, action.Decision); err != nil {
		return result, err
	}

	err = filesystem.Transfer(ctx, destination, action.Source)
	restored, err := finishAction(ctx, history, action, store.Restored, err)
	result.Actions = append(result.Actions, restored.Actions...)

	return result, err
}

// deleteOccupant requests a recoverable delete of the observed item occupying a
// restore’s source path. It returns the delete result and, when the delete
// awaits review, an error containing ErrRestorePending and any error from
// creating the delete.
func deleteOccupant(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History, action *store.Action, storedItem string, occupant *filesystem.ObservedItem) (Result, error) {
	if err := checkReplacementTrash(storedItem, home, settings); err != nil {
		return Result{}, err
	}

	deleteRequest := Request{Command: Delete, Source: action.Source, Reason: fmt.Sprintf(appstrings.Text("reason.restoreOverwrite"), action.ID), CLI: request.CLI}

	result, err := createAction(ctx, &deleteRequest, home, settings, history, occupant, request.Foreground)
	if len(result.Actions) == 0 || result.Actions[0].Status != store.Pending {
		return result, err
	}

	pendingErr := fmt.Errorf(appstrings.Text("error.restorePendingDetail"), result.Actions[0].ID, errs.ErrRestorePending, result.Actions[0].ReviewRule) //nolint:err113 // The catalog's %w wraps the static sentinel; copy remains externalized.

	return result, errors.Join(pendingErr, err)
}

// checkRestore returns the stored item’s path and whether the original source
// path is occupied. It rejects a pending or otherwise ineligible action, an
// unsafe transfer, or a failed action whose original path is occupied.
func checkRestore(home string, settings *config.Settings, action *store.Action) (destination string, occupied bool, resultErr error) {
	if action.Status == store.Pending {
		return "", false, fmt.Errorf(appstrings.Text("error.actionPendingDetail"), action.ID, errs.ErrActionPending) //nolint:err113 // The catalog's %w wraps the static sentinel; copy remains externalized.
	}

	if action.Status != store.Completed && action.Status != store.Failed {
		return "", false, fmt.Errorf("%d: %w", action.ID, errs.ErrActionResolved)
	}

	destination, err := storedDestination(action, home, settings)
	if err != nil {
		return "", false, err
	}

	if _, err = filesystem.CheckTransfer(destination, action.Source, true); err != nil {
		return "", false, err
	}

	occupied, err = filesystem.Exists(action.Source)
	if err != nil {
		return "", false, err
	}

	if action.Status == store.Failed && occupied {
		return "", false, fmt.Errorf("%d: %w", action.ID, errs.ErrActionAmbiguous)
	}

	return destination, occupied, nil
}

// finishAction asks history to record the outcome of an operation even if its
// context was canceled, using failed status when an operation error was
// supplied. It returns the supplied action in its resulting state and joins the
// operation and recording errors. If recording fails after a successful
// operation other than denial, the error includes ErrDatabaseResult.
func finishAction(ctx context.Context, history *store.History, action *store.Action, status int, operationErr error) (Result, error) {
	if operationErr != nil {
		status = store.Failed
	}
	// Final recording must survive cancellation after a filesystem operation.
	recordErr := history.Finish(context.WithoutCancel(ctx), action, status, operationErr)
	if recordErr != nil && operationErr == nil && status != store.Denied {
		recordErr = fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseResult, recordErr)
	}

	return Result{Actions: []store.Action{*action}}, errors.Join(operationErr, recordErr)
}
