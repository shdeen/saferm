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

// Outcome identifies the result of a desktop request.
type Outcome string

// Desktop request outcomes describe what the caller should display.
//   - Completed: the request succeeded
//   - Confirmation: the request needs an answer to the question in the result
//   - Pending: the requested action or a deletion required for restore awaits review
//   - Canceled: the request was canceled or its deadline expired
//   - Failed: the request returned another error
const (
	Completed    Outcome = "completed"
	Confirmation Outcome = "confirmation"
	Pending      Outcome = "pending"
	Canceled     Outcome = "canceled"
	Failed       Outcome = "failed"
)

// OperationResponse contains the result of a desktop request, including partial results
// on failure.
// The list uses Go field names. JSON and TypeScript use lower camel case,
// so Outcome becomes outcome.
//   - Result: the data returned by the operation
//   - Error: the error message, or an empty string on success
//   - Outcome: the status of the request
type OperationResponse struct {
	Result  saferm.Result `json:"result"`
	Error   string        `json:"error"`
	Outcome Outcome       `json:"outcome"`
}

// Run submits a desktop copy of the request to saferm.Run and returns the operation
// result, outcome, and any error message.
func (*OperationService) Run(ctx context.Context, request *saferm.Request) OperationResponse {
	result, err := saferm.Run(ctx, adaptRequest(request))

	response := OperationResponse{Result: result, Outcome: nameOutcome(request, result, err)}
	if err != nil {
		response.Error = err.Error()
	}

	return response
}

// adaptRequest returns a copy with the command-line and force options cleared. It marks
// only restores as foreground requests and assigns GUI as requester with an empty
// description for deletes and moves. It returns nil for a nil request.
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

// nameOutcome returns Pending for a successful delete or move if its first action is
// pending and Completed for other successful requests. It returns Failed on error
// with three exceptions.
//   - It returns Confirmation for ErrConfirmation alone when the result contains a question.
//   - It returns Pending for ErrRestorePending alone.
//   - It returns Canceled when every cause indicates cancellation or deadline expiry.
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
