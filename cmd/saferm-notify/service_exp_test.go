package main

// Invariants tested:
//  1. Failed decisions: A notification decision that fails is logged and hands the GUI its diagnostic and its partial result.
//  2. Mixed decision errors: A decision whose error joins another cause to the wait for a question is a failed decision and asks nothing.
//  3. Unusable responses: A response that reports an error is logged, and a response without a usable ID or with an unknown action decides nothing and logs nothing.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// TestFailedNotification verifies invariant #1: Failed decisions.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Approve on a move that was denied elsewhere returns an activation with the
// move's ID, no decision, and a diagnostic that says the action is not
// eligible. Approve on an occupying delete whose waiting move lost its source
// returns an activation with the delete's ID, a diagnostic that reports the
// failed inspection, and a result that holds the completed delete and the
// pending move; the occupant is in trash. Both activations open the GUI, and
// both diagnostics are appended to the log after the line that it held.
func TestFailedNotification(t *testing.T) {
	for _, change := range []string{"resolved", "missing_source"} {
		t.Run(change, func(t *testing.T) {
			home := prepareHome(t)
			movedAction, deletedAction := recordLinkedPair(t, home)

			logPath := filepath.Join(home, config.Directory, "notifications.log")
			if err := os.WriteFile(logPath, []byte("previous diagnostic\n"), 0o600); err != nil {
				t.Fatalf("💣 diagnostic history: %v", err)
			}

			decidedID, expectedError := movedAction.ID, errs.ErrActionResolved

			var err error
			if change == "resolved" {
				_, err = saferm.Run(t.Context(), &saferm.Request{Command: saferm.Dispose, ID: "2", Decision: store.DenyDecision})
			} else {
				decidedID, expectedError = deletedAction.ID, errs.ErrFileInspect
				err = os.Remove(movedAction.Source)
			}

			if err != nil {
				t.Fatalf("💣 change the pending requests: %v", err)
			}

			activation, hasActivation := decideNotification(decidedID, store.ApproveDecision)
			if !hasActivation || activation.ID != decidedID || activation.Decision != "" || !strings.Contains(activation.Failure, expectedError.Error()) {
				t.Errorf("✗ activation for a failed decision: %+v, %v", activation, hasActivation)
			}

			if change == "missing_source" {
				statuses := make(map[int64]int)
				for _, action := range activation.Result.Actions {
					statuses[action.ID] = action.Status
				}

				if len(statuses) != 2 || statuses[deletedAction.ID] != store.Completed || statuses[movedAction.ID] != store.Pending {
					t.Errorf("✗ partial result: %+v", activation.Result.Actions)
				}

				contents, readErr := os.ReadFile(filepath.Join(deletedAction.TrashPath, deletedAction.TrashID))
				if readErr != nil || string(contents) != "occupying contents" {
					t.Errorf("✗ occupant is not in trash: %q, %v", contents, readErr)
				}
			}

			diagnostics, readErr := os.ReadFile(logPath)
			if readErr != nil || !strings.HasPrefix(string(diagnostics), "previous diagnostic\n") || !strings.Contains(string(diagnostics), expectedError.Error()) {
				t.Errorf("✗ diagnostic history lost: %q, %v", diagnostics, readErr)
			}

			if !t.Failed() {
				t.Log("✓ the failed decision reaches the log and the GUI")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ failed notification decisions keep their diagnostic and result")
	}
}

// TestMixedDecisionErrors verifies invariant #2: Mixed decision errors.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// For a decision whose result holds a question and whose error joins the wait
// for that question with a failure to close history, the activation has the
// action's ID, no decision, and a diagnostic that holds both errors, and the
// log holds the failure. For the same result with the wait for the question
// alone, the activation has the decision and no diagnostic, and nothing is
// logged.
func TestMixedDecisionErrors(t *testing.T) {
	home := prepareHome(t)
	logPath := filepath.Join(home, config.Directory, "notifications.log")
	result := saferm.Result{Confirmation: &saferm.Confirmation{Prompt: "Approve both?", MoveID: 7, BlockerID: 8}}

	activation, hasActivation := chooseActivation(7, store.ApproveDecision, result, fmt.Errorf("%d: %w", 7, errs.ErrConfirmation))
	if !hasActivation || activation.ID != 7 || activation.Decision != store.ApproveDecision || activation.Failure != "" || activation.Result.Confirmation == nil {
		t.Errorf("✗ activation for a question alone: %+v, %v", activation, hasActivation)
	}

	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Errorf("✗ a question alone was logged: %v", err)
	}

	mixedErr := errors.Join(fmt.Errorf("%d: %w", 7, errs.ErrConfirmation), errs.ErrDatabaseClose)

	activation, hasActivation = chooseActivation(7, store.ApproveDecision, result, mixedErr)
	if !hasActivation || activation.ID != 7 || activation.Decision != "" || activation.Failure != mixedErr.Error() {
		t.Errorf("✗ activation for a question joined with a failure: %+v, %v", activation, hasActivation)
	}

	diagnostics, readErr := os.ReadFile(logPath)
	if readErr != nil || !strings.Contains(string(diagnostics), errs.ErrDatabaseClose.Error()) {
		t.Errorf("✗ the joined failure is not logged: %q, %v", diagnostics, readErr)
	}

	if !t.Failed() {
		t.Log("✓ a question joined with a failure is a failed decision")
	}
}

// TestUnusableResponses verifies invariant #3: Unusable responses.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A response that carries an error appends that error to the diagnostic log.
// A response whose ID is no number, a response whose ID is zero, and a
// response with an unknown action identifier each leave the pending move and
// its pending delete as they were and add nothing to the log.
func TestUnusableResponses(t *testing.T) {
	home := prepareHome(t)
	movedAction, deletedAction := recordLinkedPair(t, home)
	logPath := filepath.Join(home, config.Directory, "notifications.log")
	service := &Service{}

	for _, response := range []notifications.NotificationResponse{
		{ID: "seven", ActionIdentifier: store.ApproveDecision},
		{ID: "0", ActionIdentifier: store.DenyDecision},
		{ID: "1", ActionIdentifier: "unknown"},
	} {
		service.respond(notifications.NotificationResult{Response: response})
	}

	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Errorf("✗ an unusable response was logged: %v", err)
	}

	for _, action := range []store.Action{movedAction, deletedAction} {
		viewResult, readErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(action.ID, 10)})
		if readErr != nil || len(viewResult.Actions) != 1 || viewResult.Actions[0].Status != store.Pending {
			t.Errorf("✗ an unusable response decided an action: %+v, %v", viewResult, readErr)
		}
	}

	service.respond(notifications.NotificationResult{Error: errs.ErrNotificationReceive})

	diagnostics, readErr := os.ReadFile(logPath)
	if readErr != nil || !strings.Contains(string(diagnostics), errs.ErrNotificationReceive.Error()) {
		t.Errorf("✗ response error not logged: %q, %v", diagnostics, readErr)
	}

	if !t.Failed() {
		t.Log("✓ unusable responses decide nothing")
	}
}
