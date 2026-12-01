package saferm

import (
	"context"
	"fmt"
	"time"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/store"
)

// purge calls purgeAction for each requested ID and returns the resulting
// actions and diagnostics. A failed lookup or purge adds a problem and
// processing continues. It returns ErrBatchPartial if any problems occurred.
func purge(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History) (Result, error) {
	result := Result{Actions: make([]store.Action, 0, len(request.IDs))}
	for _, idText := range request.IDs {
		actionID, err := parseID(idText)
		if err != nil {
			return result, err
		}

		action, err := history.Get(ctx, actionID)
		if err == nil {
			var removal Result

			removal, err = purgeAction(ctx, home, settings, history, &action)
			result.Actions = append(result.Actions, removal.Actions...)
		}

		if err != nil {
			result.Problems = append(result.Problems, errs.Unescape(err.Error()))
		}
	}

	if len(result.Problems) > 0 {
		return result, errs.ErrBatchPartial
	}

	return result, nil
}

// purgeAction claims a completed or failed delete, removes its trash item, and
// records the outcome in history and in the supplied action. It returns the
// recorded result or an error if the action or item is ineligible.
func purgeAction(ctx context.Context, home string, settings *config.Settings, history *store.History, action *store.Action) (Result, error) {
	if action.InProgress {
		return Result{}, fmt.Errorf("%d: %w", action.ID, errs.ErrActionBusy)
	}

	if action.Type != Delete || (action.Status != store.Completed && action.Status != store.Failed) {
		return Result{}, fmt.Errorf("%d: %w", action.ID, errs.ErrActionResolved)
	}

	trashItem, err := storedDestination(action, home, settings)
	if err != nil {
		return Result{}, err
	}

	exists, err := filesystem.Exists(trashItem)
	if err != nil {
		return Result{}, err
	}

	if !exists {
		return Result{}, fmt.Errorf("%d, %q: %w", action.ID, trashItem, errs.ErrFileMissing)
	}

	if err := history.Claim(ctx, action, Purge, action.Decision); err != nil {
		return Result{}, err
	}

	err = filesystem.Remove(ctx, trashItem)

	return finishAction(ctx, history, action, store.Purged, err)
}

// cleanup deletes eligible records from history and returns their IDs. It
// collects inspection and deletion failures in the result and returns
// ErrBatchPartial if any occurred.
func cleanup(ctx context.Context, request *Request, home string, settings *config.Settings, history *store.History) (Result, error) {
	days, err := settings.Retention()
	if err != nil {
		return Result{}, err
	}

	actions, err := history.List(ctx, "", 0)
	if err != nil {
		return Result{}, err
	}

	result := Result{Removed: make([]int64, 0)}

	for actionIndex := range actions {
		action := &actions[actionIndex]

		eligible, inspectErr := cleanupEligible(action, home, settings, days, request.Orphans)
		if eligible && inspectErr == nil {
			inspectErr = history.Delete(ctx, action)
			if inspectErr == nil {
				result.Removed = append(result.Removed, action.ID)
			}
		}

		if inspectErr != nil {
			result.Problems = append(result.Problems, errs.Unescape(inspectErr.Error()))
		}
	}

	if len(result.Problems) > 0 {
		return result, errs.ErrBatchPartial
	}

	return result, nil
}

// cleanupEligible reports whether the action’s history record may be deleted
// under the supplied retention period and orphan policy. In-progress actions
// return ErrActionBusy, pending actions are retained, and restored, purged, or
// denied actions require an expired resolution time. For completed and failed
// actions it also checks recovery paths.
func cleanupEligible(action *store.Action, home string, settings *config.Settings, days int, orphans bool) (bool, error) {
	if action.InProgress {
		return false, fmt.Errorf("%d: %w", action.ID, errs.ErrActionBusy)
	}

	if action.Status == store.Pending {
		return false, nil
	}

	expired := !action.ResolvedAt.IsZero() && time.Since(action.ResolvedAt)/retentionDay >= time.Duration(days)
	if action.Status == store.Restored || action.Status == store.Purged || action.Status == store.Denied {
		return expired, nil
	}

	return inspectRecovery(action, home, settings, expired, orphans)
}

// inspectRecovery reports whether a completed or failed action’s record can be
// removed, given expiry and whether cleanup includes orphans. An expired
// completed move qualifies, as does any completed action with a missing
// destination when orphans are included. A failed action qualifies only if its
// destination is missing and either it has expired or orphan cleanup finds its
// source missing too.
func inspectRecovery(action *store.Action, home string, settings *config.Settings, expired, orphans bool) (bool, error) {
	destination, err := storedDestination(action, home, settings)
	if err != nil {
		return false, err
	}

	exists, err := filesystem.Exists(destination)
	if err != nil {
		return false, err
	}

	if action.Status == store.Completed {
		if !exists && orphans {
			return true, nil
		}

		return action.Type == Move && expired, nil
	}

	if exists {
		return false, nil
	}

	sourceExists, err := filesystem.Exists(action.Source)
	if err != nil {
		return false, err
	}

	return expired || (orphans && !sourceExists), nil
}

// retentionDay is the length of one day of the retention period.
const retentionDay = 24 * time.Hour
