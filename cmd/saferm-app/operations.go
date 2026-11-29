package main

import (
	"context"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// desktopRequester is the requester that history records for a delete or move
// that was made in the GUI.
const desktopRequester = "GUI"

// OperationService lets the frontend run SafeRM operations and edit settings.
type OperationService struct{}

// Outcome names what became of a request that Run carried out.
type Outcome string

// Outcomes of a request.
//   - Completed: the request finished, or it looked something up
//   - Confirmation: nothing changed, and Result.Confirmation holds the question to ask first
//   - Pending: the request awaits a review decision: the delete or move that it asked for was saved pending, or its restore waits for the pending delete of the item at the original path
//   - Canceled: the request was canceled before it finished
//   - Failed: the request reported an error, which Result's actions and problems may accompany
const (
	Completed    Outcome = "completed"
	Confirmation Outcome = "confirmation"
	Pending      Outcome = "pending"
	Canceled     Outcome = "canceled"
	Failed       Outcome = "failed"
)

// OperationResponse carries an operation's result together with its error
// message, which is empty on success, and its outcome. A Go error return would
// make Wails reject the call and discard the result.
type OperationResponse struct {
	Result  saferm.Result `json:"result"`
	Error   string        `json:"error"`
	Outcome Outcome       `json:"outcome"`
}

// Run carries out the request through saferm.Run, as the desktop request that
// adaptRequest returns for it, and returns the result with any error as text
// and with the outcome that nameOutcome returns.
func (*OperationService) Run(ctx context.Context, request *saferm.Request) OperationResponse {
	result, err := saferm.Run(ctx, adaptRequest(request))

	response := OperationResponse{Result: result, Outcome: nameOutcome(request, result, err)}
	if err != nil {
		response.Error = err.Error()
	}

	return response
}

// adaptRequest returns the request as the desktop carries it out, whatever
// the supplied request says about these:
//   - it is not a command-line request and is not forced, so a replacement always returns its question
//   - a restore is a foreground restore, because the GUI shows the restore's outcome itself
//   - a delete or move has the requester GUI and no description
//
// It returns nil for a nil request.
func adaptRequest(request *saferm.Request) *saferm.Request {
	if request == nil {
		return nil
	}

	desktopRequest := *request
	desktopRequest.CLI, desktopRequest.Force, desktopRequest.Foreground = false, false, request.Command == saferm.Restore

	if request.Command == saferm.Delete || request.Command == saferm.Move {
		desktopRequest.Requester, desktopRequest.Description = desktopRequester, ""
	}

	return &desktopRequest
}

// nameOutcome names what became of a request, given the result and the
// error that saferm.Run returned for it:
//   - without an error, a delete or move whose own action was saved pending is Pending, and every other request is Completed
//   - an error that is only the wait for a question, with that question in the result, is Confirmation
//   - an error that is only a restore's wait for a pending delete is Pending
//   - an error that is only a cancellation is Canceled
//   - every other error is Failed, also when it joins another cause to one of those three
func nameOutcome(request *saferm.Request, result saferm.Result, runErr error) Outcome {
	switch {
	case runErr == nil:
		isCreation := request != nil && (request.Command == saferm.Delete || request.Command == saferm.Move)
		if isCreation && len(result.Actions) > 0 && result.Actions[0].Status == store.Pending {
			return Pending
		}

		return Completed
	case result.Confirmation != nil && errs.HasOnlyCauses(runErr, errs.ErrConfirmation):
		return Confirmation
	case errs.HasOnlyCauses(runErr, errs.ErrRestorePending):
		return Pending
	case errs.HasOnlyCauses(runErr, errs.ErrOperationCanceled, context.Canceled, context.DeadlineExceeded):
		return Canceled
	default:
		return Failed
	}
}

// Statuses returns each action status code keyed by its name.
func (*OperationService) Statuses() map[string]int {
	return map[string]int{
		"completed": store.Completed,
		"pending":   store.Pending,
		"denied":    store.Denied,
		"restored":  store.Restored,
		"purged":    store.Purged,
		"failed":    store.Failed,
	}
}
