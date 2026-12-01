package store

import (
	"strings"
	"time"

	"github.com/shdeen/saferm/internal/filesystem"
)

// Action types and decisions identify the request and the response recorded in
// history.
//   - DeleteType: a recoverable delete.
//   - MoveType: a move from the source to the destination.
//   - ApproveDecision: approval of a pending action.
//   - DenyDecision: denial of a pending action.
const (
	DeleteType      = "delete"
	MoveType        = "move"
	ApproveDecision = "approve"
	DenyDecision    = "deny"
)

// Recorded statuses describe the current outcome of an action.
//   - Completed: the requested delete or move succeeded.
//   - Pending: the action awaits review or completion of its occupying delete.
//   - Denied: the pending action was denied.
//   - Restored: the item was returned to its source path.
//   - Purged: the deleted item was permanently removed from trash.
//   - Failed: the most recent operation failed.
const (
	Completed = 1
	Pending   = 2
	Denied    = 3
	Restored  = 4
	Purged    = 5
	Failed    = 6
)

// Action records one delete or move in SafeRM history. JSON and TypeScript
// lowercase the first letter of the listed Go names and use id for ID.
//   - ID: the action’s database identifier, or zero before insertion.
//   - Type: the requested action type, delete or move.
//   - Status: the recorded action status.
//   - Source: the resolved source path.
//   - Destination: the resolved destination path for a move.
//   - TrashID: the name assigned to a deleted item in the trash directory.
//   - TrashPath: the trash directory configured when the delete was requested.
//   - Reason: the reason supplied for the request.
//   - Requester: the optional name of the requester.
//   - Description: the optional description supplied with the request.
//   - CreatedAt: the time the action was inserted.
//   - UpdatedAt: the time the record last changed.
//   - ResolvedAt: the time the most recent operation finished, or zero if none has finished.
//   - ReviewRule: the pattern that required approval.
//   - BlockerID: the ID of the move’s occupying delete, or zero if there is none.
//   - Decision: the recorded approval or denial, if any.
//   - Failure: the accumulated diagnostics for the action.
//   - Operation: the operation most recently started on the action.
//   - InProgress: whether a claimed operation has yet to finish.
//   - ObservedSource: the optional source observation stored in history and omitted from JSON and TypeScript.
type Action struct {
	ID          int64     `json:"id"`
	Type        string    `json:"type"`
	Status      int       `json:"status"`
	Source      string    `json:"source"`
	Destination string    `json:"destination,omitempty"`
	TrashID     string    `json:"trashID,omitempty"`
	TrashPath   string    `json:"trashPath,omitempty"`
	Reason      string    `json:"reason"`
	Requester   string    `json:"requester,omitempty"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	ResolvedAt  time.Time `json:"resolvedAt,omitzero"`
	ReviewRule  string    `json:"reviewRule,omitempty"`
	BlockerID   int64     `json:"blockerID,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Failure     string    `json:"failure,omitempty"`
	Operation   string    `json:"operation,omitempty"`
	InProgress  bool      `json:"inProgress"`

	ObservedSource *filesystem.ObservedItem `json:"-"`
}

// Resolve sets the action’s status and resolution and update times, clears the
// in-progress flag, and appends any diagnostic to the action’s failure history.
func (action *Action) Resolve(status int, diagnostic error) {
	action.Status, action.InProgress = status, false
	action.UpdatedAt = time.Now().UTC()
	action.ResolvedAt = action.UpdatedAt

	if diagnostic != nil {
		action.Failure = strings.TrimPrefix(action.Failure+"\n"+formatTime(action.ResolvedAt)+" "+action.Operation+": "+diagnostic.Error(), "\n")
	}
}
