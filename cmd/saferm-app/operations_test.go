package main

// Invariants tested:
//  1. Shared operations: GUI requests use the same history and filesystem behavior as the CLI.
//  2. Partial results: Errors preserve successful actions and individual failures.
//  3. Confirmation: Replacements wait for explicit consent and preserve their prompt and path.
//  4. Restore partial results: The adapter returns occupying deletes alongside review or history errors.
//  5. Linked responses: The adapter preserves both actions, complete consent metadata, and partial failures.
//  6. Request outcomes: A response names what became of its request, and an error beside a pending action or a question makes the outcome a failure.
//  7. Desktop requests: A delete or move made through the service is recorded with the requester GUI and no description, and nothing a request carries lets it replace an item without a question.
//  8. Consent round trip: The item of a question, carried through JSON and back with the confirmed request, lets that request replace exactly that unchanged item.
//  9. Foreground restore: The pending delete that a restore saves for a protected item at the original path is not pushed to the notifier, and the pending action of any other request is.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/notify"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// TestSharedOperations verifies invariant #1: Shared operations.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// The desktop delete records a pending GUI request. Approval completes the delete,
// restore returns the original bytes, and the shared restored-action history contains
// that ID.
func TestSharedOperations(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	sourcePath := filepath.Join(homeDirectory, ".review")
	if err := os.WriteFile(sourcePath, []byte("recoverable contents"), 0o600); err != nil {
		t.Fatalf("💣 create source: %v", err)
	}

	writeReviewRules(t, homeDirectory, sourcePath)

	service := OperationService{}

	response := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: sourcePath, Reason: "review this deletion", Requester: "human"})
	if response.Error != "" || len(response.Result.Actions) != 1 {
		t.Fatalf("💣 no action available for inspection: %+v", response)
	}

	action := response.Result.Actions[0]
	if action.Status != store.Pending || action.Requester != "GUI" {
		t.Errorf("✗ pending request metadata: %+v", action)
	}

	response = service.Run(t.Context(), &saferm.Request{Command: saferm.Dispose, ID: strconv.FormatInt(action.ID, 10), Decision: store.ApproveDecision})
	if response.Error != "" || len(response.Result.Actions) != 1 || response.Result.Actions[0].Status != store.Completed {
		t.Errorf("✗ approval: %+v", response)
	}

	response = service.Run(t.Context(), &saferm.Request{Command: saferm.Restore, ID: strconv.FormatInt(action.ID, 10)})
	if response.Error != "" {
		t.Errorf("✗ restore: %+v", response)
	}

	contents, err := os.ReadFile(sourcePath)
	if err != nil || string(contents) != "recoverable contents" {
		t.Errorf("✗ restored contents: %q, %v", contents, err)
	}

	listed, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List, Status: "restored"})
	if err != nil || len(listed.Actions) != 1 || listed.Actions[0].ID != action.ID {
		t.Errorf("✗ shared history: %+v, %v", listed, err)
	}

	if !t.Failed() {
		t.Log("✓ GUI requests share review, recovery, and history")
	}
}

// TestPartialResults verifies invariant #2: Partial results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Purging one valid and one missing action ID returns one purged action, one problem,
// and an error message.
func TestPartialResults(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	sourcePath := filepath.Join(homeDirectory, "disposable")
	if err := os.WriteFile(sourcePath, []byte("contents"), 0o600); err != nil {
		t.Fatalf("💣 create source: %v", err)
	}

	service := OperationService{}

	response := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: sourcePath, Reason: "test recovery"})
	if len(response.Result.Actions) != 1 {
		t.Fatalf("💣 no action to purge: %+v", response)
	}

	actionID := strconv.FormatInt(response.Result.Actions[0].ID, 10)

	response = service.Run(t.Context(), &saferm.Request{Command: saferm.Purge, IDs: []string{actionID, "999999"}})
	if response.Error == "" || len(response.Result.Problems) != 1 || len(response.Result.Actions) != 1 || response.Result.Actions[0].Status != store.Purged {
		t.Errorf("✗ partial result lost: %+v", response)
	}

	if !t.Failed() {
		t.Log("✓ batch errors preserve successful outcomes")
	}
}

// TestConfirmation verifies invariant #3: Confirmation.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// A configuration reset returns the configuration path and a prompt while the file
// retains its custom contents. After confirmation, the response contains settings and
// a notice with no error.
func TestConfirmation(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	if err := config.Setup(t.Context(), homeDirectory, false); err != nil {
		t.Fatalf("💣 install configuration: %v", err)
	}

	configPath := filepath.Join(homeDirectory, config.Directory, config.Filename)

	customDocument := "retain-period = 90\n"
	if err := os.WriteFile(configPath, []byte(customDocument), 0o600); err != nil {
		t.Fatalf("💣 customize configuration: %v", err)
	}

	service := OperationService{}
	request := saferm.Request{Command: saferm.Config, Setup: true, Reset: true}

	response := service.Run(t.Context(), &request)
	if response.Result.Confirmation == nil || response.Result.Confirmation.Path != configPath || response.Result.Confirmation.Prompt == "" {
		t.Errorf("✗ confirmation not preserved: %+v", response)
	}

	contents, err := os.ReadFile(configPath)
	if err != nil || string(contents) != customDocument {
		t.Errorf("✗ configuration changed before consent: %q, %v", contents, err)
	}

	request.Confirmed = true

	response = service.Run(t.Context(), &request)
	if response.Error != "" || response.Result.Config == nil || response.Result.Notice == "" {
		t.Errorf("✗ confirmed reset: %+v", response)
	}

	if !t.Failed() {
		t.Log("✓ configuration replacement requires consent")
	}
}

// TestRestorePartialResults verifies invariant #4: Restore partial results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// An occupied restore asks for confirmation with the original path. After consent, a
// protected occupant returns its pending delete and ErrRestorePending. A rejected
// history update returns ErrDatabaseWrite, the completed occupant delete before the
// original action, and the occupant’s original contents in trash.
func TestRestorePartialResults(t *testing.T) {
	for _, reviewOccupant := range []bool{false, true} {
		t.Run("review_occupant="+strconv.FormatBool(reviewOccupant), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			source := filepath.Join(home, "source")
			if err := os.WriteFile(source, []byte("original contents"), 0o600); err != nil {
				t.Fatalf("💣 original file: %v", err)
			}

			service := OperationService{}

			created := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: source, Reason: "retain original"})
			if created.Error != "" || len(created.Result.Actions) != 1 {
				t.Fatalf("💣 original action: %+v", created)
			}

			original := created.Result.Actions[0]

			if err := os.WriteFile(source, []byte("occupying contents"), 0o600); err != nil {
				t.Fatalf("💣 occupant file: %v", err)
			}

			if reviewOccupant {
				document := fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", original.TrashPath, source)
				if err := os.WriteFile(filepath.Join(home, config.Directory, config.Filename), []byte(document), 0o600); err != nil {
					t.Fatalf("💣 review configuration: %v", err)
				}
			} else {
				rejectRestoreRecording(t, home)
			}

			request := saferm.Request{Command: saferm.Restore, ID: strconv.FormatInt(original.ID, 10)}

			response := service.Run(t.Context(), &request)
			if response.Result.Confirmation == nil || response.Result.Confirmation.Path != original.Source || !strings.Contains(response.Error, errs.ErrConfirmation.Error()) {
				t.Errorf("✗ restore confirmation was discarded: %+v", response)
			}

			request.Confirmed = true
			if response.Result.Confirmation != nil {
				request.ConfirmedOccupant = response.Result.Confirmation.Occupant
			}

			response = service.Run(t.Context(), &request)
			if response.Error == "" || len(response.Result.Actions) == 0 || response.Result.Actions[0].ID == original.ID {
				t.Errorf("✗ restore error discarded occupying delete: %+v", response)

				return
			}

			deleted := response.Result.Actions[0]
			if reviewOccupant {
				if len(response.Result.Actions) != 1 || deleted.Status != store.Pending || !strings.Contains(response.Error, errs.ErrRestorePending.Error()) {
					t.Errorf("✗ pending deletion result: %+v", response)
				}
			} else {
				if len(response.Result.Actions) != 2 || response.Result.Actions[1].ID != original.ID || deleted.Status != store.Completed || !strings.Contains(response.Error, errs.ErrDatabaseWrite.Error()) {
					t.Errorf("✗ partial restore result: %+v", response)
				}

				settings, err := config.Load(home)
				if err != nil {
					t.Fatalf("💣 trash configuration: %v", err)
				}

				trashPath, err := settings.Trash(home)
				if err != nil {
					t.Fatalf("💣 trash location: %v", err)
				}

				contents, err := os.ReadFile(filepath.Join(trashPath, deleted.TrashID))
				if err != nil || string(contents) != "occupying contents" {
					t.Errorf("✗ recovery location lost occupant: %q, %v", contents, err)
				}
			}

			if !t.Failed() {
				t.Log("✓ restore case preserves its required outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ desktop restore retains actions alongside errors")
	}
}

// TestLinkedResponses verifies invariant #5: Linked responses.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A reviewed replacement returns the pending move followed by its pending blocker. A
// decision on the move asks for confirmation with both IDs and the occupied path.
// Approval completes both actions and preserves the occupant in trash. Denial leaves
// it in place and marks both denied. If the moving source vanishes before approval,
// the response includes ErrFileInspect, the completed delete, and the pending move.
func TestLinkedResponses(t *testing.T) {
	for _, decision := range []string{store.ApproveDecision, store.DenyDecision, "missing_source"} {
		t.Run(decision, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			source := filepath.Join(home, "source")

			destination := filepath.Join(home, ".$& {{.Path}}")
			for path, contents := range map[string]string{source: "moving contents", destination: "occupying contents"} {
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatalf("💣 prepare files: %v", err)
				}
			}

			writeReviewRules(t, home, filepath.Join(home, ".$& [{][{].Path[}][}]"))

			service := OperationService{}

			replacement := saferm.Request{Command: saferm.Move, Source: source, Destination: destination, Reason: "replace"}

			response := service.Run(t.Context(), &replacement)
			if response.Result.Confirmation == nil {
				t.Fatalf("💣 no replacement question: %+v", response)
			}

			replacement.Confirmed, replacement.ConfirmedOccupant = true, response.Result.Confirmation.Occupant

			response = service.Run(t.Context(), &replacement)
			if response.Error != "" || len(response.Result.Actions) != 2 {
				t.Fatalf("💣 create reviewed pair: %+v", response)
			}

			moved, deleted := response.Result.Actions[0], response.Result.Actions[1]
			if moved.BlockerID != deleted.ID || moved.ID >= deleted.ID || moved.Status != store.Pending || deleted.Status != store.Pending {
				t.Errorf("✗ ordered pending pair: %+v", response)
			}

			request := saferm.Request{Command: saferm.Dispose, ID: strconv.FormatInt(moved.ID, 10), Decision: decision}
			if decision == "missing_source" {
				request.Decision = store.ApproveDecision
			}

			response = service.Run(t.Context(), &request)

			question := response.Result.Confirmation
			if question == nil {
				t.Fatalf("💣 no confirmation available: %+v", response)
			}

			if question.MoveID != moved.ID || question.BlockerID != deleted.ID || question.Path != deleted.Source || !strings.Contains(response.Error, errs.ErrConfirmation.Error()) || len(response.Result.Actions) != 2 {
				t.Errorf("✗ complete confirmation response: %+v", response)
			}

			if decision == "missing_source" {
				removed := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: source, Reason: "remove moving source before approval"})
				if removed.Error != "" {
					t.Fatalf("💣 remove source: %+v", removed)
				}
			}

			request.Confirmed = true

			response = service.Run(t.Context(), &request)
			if len(response.Result.Actions) != 2 {
				t.Errorf("✗ linked result lost actions: %+v", response)

				return
			}

			for _, action := range response.Result.Actions {
				status := store.Completed
				if decision == store.DenyDecision {
					status = store.Denied
				} else if decision == "missing_source" && action.ID == moved.ID {
					status = store.Pending
				}

				if action.Status != status {
					t.Errorf("✗ final action status: %+v", action)
				}
			}

			if decision == "missing_source" {
				if !strings.Contains(response.Error, errs.ErrFileInspect.Error()) {
					t.Errorf("✗ partial error lost: %+v", response)
				}
			} else if response.Error != "" {
				t.Errorf("✗ linked decision error: %s", response.Error)
			}

			path := deleted.Source
			contents := "occupying contents"

			if decision != store.DenyDecision {
				path = filepath.Join(deleted.TrashPath, deleted.TrashID)
			}

			preserved, err := os.ReadFile(path)
			if err != nil || string(preserved) != contents {
				t.Errorf("✗ occupant not preserved: %q, %v", preserved, err)
			}

			if !t.Failed() {
				t.Log("✓ linked response preserves actions, consent, and errors")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ desktop linked outcomes are complete")
	}
}

// TestRequestOutcomes verifies invariant #6: Request outcomes.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A successful delete or view returns Completed, even when the viewed action is
// pending. A protected delete returns Pending with no diagnostic. Restoring onto an
// occupied path returns Confirmation with the occupant. A protected occupant returns
// Pending with ErrRestorePending and a pending delete after confirmation. A malformed
// rule makes a delete or blocked restore return Failed while preserving the pending
// action. A missing action returns Failed with ErrActionMissing. A canceled context
// returns Canceled with a diagnostic.
func TestRequestOutcomes(t *testing.T) {
	home := prepareHome(t)
	writeReviewRules(t, home)

	service := OperationService{}
	originalPath := writeServiceFile(t, filepath.Join(home, "original"), "original contents")
	protectedPath := writeServiceFile(t, filepath.Join(home, "protected"), "protected contents")

	deleteResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: originalPath, Reason: "remove"})
	if deleteResponse.Outcome != Completed || deleteResponse.Error != "" || len(deleteResponse.Result.Actions) != 1 {
		t.Fatalf("💣 no completed delete to restore: %+v", deleteResponse)
	}

	originalID := strconv.FormatInt(deleteResponse.Result.Actions[0].ID, 10)

	writeServiceFile(t, originalPath, "occupying contents")
	writeReviewRules(t, home, protectedPath)

	pendingResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: protectedPath, Reason: "remove"})
	if pendingResponse.Outcome != Pending || pendingResponse.Error != "" || len(pendingResponse.Result.Actions) != 1 || pendingResponse.Result.Actions[0].Status != store.Pending {
		t.Fatalf("💣 no pending delete to view: %+v", pendingResponse)
	}

	if viewResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(pendingResponse.Result.Actions[0].ID, 10)}); viewResponse.Outcome != Completed {
		t.Errorf("✗ view of a pending action: %+v", viewResponse)
	}

	questionResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Restore, ID: originalID})
	if questionResponse.Outcome != Confirmation || questionResponse.Result.Confirmation == nil || questionResponse.Result.Confirmation.Occupant == nil {
		t.Fatalf("💣 no question to confirm: %+v", questionResponse)
	}

	if missingResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Restore, ID: "999999"}); missingResponse.Outcome != Failed || !strings.Contains(missingResponse.Error, errs.ErrActionMissing.Error()) {
		t.Errorf("✗ restore of a missing action: %+v", missingResponse)
	}

	canceledContext, cancel := context.WithCancel(t.Context())
	cancel()

	if canceledResponse := service.Run(canceledContext, &saferm.Request{Command: saferm.Restore, ID: originalID}); canceledResponse.Outcome != Canceled || canceledResponse.Error == "" {
		t.Errorf("✗ canceled request: %+v", canceledResponse)
	}

	confirmedRequest := saferm.Request{Command: saferm.Restore, ID: originalID, Confirmed: true, ConfirmedOccupant: questionResponse.Result.Confirmation.Occupant}

	for _, malformedRule := range []bool{false, true} {
		patterns := []string{originalPath}
		if malformedRule {
			patterns = append(patterns, "[abc")
		}

		writeReviewRules(t, home, patterns...)

		blockedResponse := service.Run(t.Context(), &confirmedRequest)

		expectedOutcome := Pending
		if malformedRule {
			expectedOutcome = Failed
		}

		if blockedResponse.Outcome != expectedOutcome || !strings.Contains(blockedResponse.Error, errs.ErrRestorePending.Error()) || strings.Contains(blockedResponse.Error, errs.ErrRuleMalformed.Error()) != malformedRule {
			t.Errorf("✗ restore onto a protected occupant, malformed rule %v: %q, %s", malformedRule, blockedResponse.Outcome, blockedResponse.Error)
		}

		if len(blockedResponse.Result.Actions) != 1 || blockedResponse.Result.Actions[0].Status != store.Pending || blockedResponse.Result.Actions[0].Source != originalPath {
			t.Errorf("✗ the pending delete is not in the result: %+v", blockedResponse.Result)
		}
	}

	otherPath := writeServiceFile(t, filepath.Join(home, "other"), "other contents")

	savedResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: otherPath, Reason: "remove"})
	if savedResponse.Outcome != Failed || !strings.Contains(savedResponse.Error, errs.ErrRuleMalformed.Error()) || len(savedResponse.Result.Actions) != 1 || savedResponse.Result.Actions[0].Status != store.Pending {
		t.Errorf("✗ delete while a rule is malformed: %+v", savedResponse)
	}

	if !t.Failed() {
		t.Log("✓ every response names its request's outcome")
	}
}

// TestDesktopRequests verifies invariant #7: Desktop requests.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A delete and a move that arrive with another requester, a description, and
// the command-line mark are recorded with the requester GUI and no
// description. A move and a restore that arrive with the force mark still
// return the replacement question for an occupied path, record nothing, and
// leave both files as they were.
func TestDesktopRequests(t *testing.T) {
	home := prepareHome(t)
	writeReviewRules(t, home)

	service := OperationService{}
	deletedSource := writeServiceFile(t, filepath.Join(home, "deleted"), "deleted contents")
	movedSource := writeServiceFile(t, filepath.Join(home, "moved"), "moved contents")

	for _, request := range []saferm.Request{
		{Command: saferm.Delete, Source: deletedSource, Reason: "remove", Requester: "Agent", Description: "typed", CLI: true},
		{Command: saferm.Move, Source: movedSource, Destination: filepath.Join(home, "destination"), Reason: "file", Requester: "Agent", Description: "typed", CLI: true},
	} {
		response := service.Run(t.Context(), &request)
		if response.Outcome != Completed || len(response.Result.Actions) != 1 {
			t.Fatalf("💣 no recorded %s to inspect: %+v", request.Command, response)
		}

		if action := response.Result.Actions[0]; action.Requester != "GUI" || action.Description != "" || action.Type != request.Command || action.Reason != request.Reason {
			t.Errorf("✗ recorded %s: %+v", request.Command, action)
		}
	}

	occupantPath := writeServiceFile(t, deletedSource, "occupying contents")
	forcedSource := writeServiceFile(t, filepath.Join(home, "forced"), "forced contents")

	for _, request := range []saferm.Request{
		{Command: saferm.Move, Source: forcedSource, Destination: occupantPath, Reason: "replace", Force: true},
		{Command: saferm.Restore, ID: "1", Force: true},
	} {
		response := service.Run(t.Context(), &request)
		if response.Outcome != Confirmation || response.Result.Confirmation == nil {
			t.Errorf("✗ forced %s did not ask: %+v", request.Command, response)
		}
	}

	if contents, err := os.ReadFile(occupantPath); err != nil || string(contents) != "occupying contents" {
		t.Errorf("✗ occupant changed without a question: %q, %v", contents, err)
	}

	if listed, err := service.List(t.Context(), "", "", 1, 0); err != nil || listed.Total != 2 {
		t.Errorf("✗ a forced request was recorded: %+v, %v", listed, err)
	}

	if !t.Failed() {
		t.Log("✓ desktop requests are attributed to the GUI and always ask before replacing")
	}
}

// TestConsentRoundTrip verifies invariant #8: Consent round trip.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A confirmed restore carries the occupant from a JSON-encoded and decoded question.
// If another file now occupies the path, the service returns a new question and
// preserves that file. Once the original occupant returns, the same request restores
// the deleted bytes and moves the occupant’s bytes to trash.
func TestConsentRoundTrip(t *testing.T) {
	home := prepareHome(t)
	writeReviewRules(t, home)

	service := OperationService{}
	originalPath := writeServiceFile(t, filepath.Join(home, "original"), "original contents")

	deleteResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: originalPath, Reason: "remove"})
	if deleteResponse.Outcome != Completed || len(deleteResponse.Result.Actions) != 1 {
		t.Fatalf("💣 no completed delete to restore: %+v", deleteResponse)
	}

	writeServiceFile(t, originalPath, "occupying contents")

	encodedResponse, err := json.Marshal(service.Run(t.Context(), &saferm.Request{Command: saferm.Restore, ID: "1"}))
	if err != nil {
		t.Fatalf("💣 encode the question: %v", err)
	}

	var questionResponse OperationResponse
	if err = json.Unmarshal(encodedResponse, &questionResponse); err != nil || questionResponse.Outcome != Confirmation || questionResponse.Result.Confirmation == nil {
		t.Fatalf("💣 no decoded question: %+v, %v", questionResponse, err)
	}

	encodedOccupant, err := json.Marshal(questionResponse.Result.Confirmation.Occupant)
	if err != nil {
		t.Fatalf("💣 encode the occupant: %v", err)
	}

	var occupant filesystem.ObservedItem
	if err = json.Unmarshal(encodedOccupant, &occupant); err != nil {
		t.Fatalf("💣 decode the occupant: %v", err)
	}

	confirmedRequest := saferm.Request{Command: saferm.Restore, ID: "1", Confirmed: true, ConfirmedOccupant: &occupant}

	setAsidePath := filepath.Join(home, "set-aside")
	if err = os.Rename(originalPath, setAsidePath); err != nil {
		t.Fatalf("💣 set the occupant aside: %v", err)
	}

	writeServiceFile(t, originalPath, "newer occupying contents")

	if repeatedQuestion := service.Run(t.Context(), &confirmedRequest); repeatedQuestion.Outcome != Confirmation {
		t.Errorf("✗ a yes covered another item: %+v", repeatedQuestion)
	}

	if contents, readErr := os.ReadFile(originalPath); readErr != nil || string(contents) != "newer occupying contents" {
		t.Errorf("✗ the newer occupant changed: %q, %v", contents, readErr)
	}

	if err = os.Rename(setAsidePath, originalPath); err != nil {
		t.Fatalf("💣 put the occupant back: %v", err)
	}

	restoreResponse := service.Run(t.Context(), &confirmedRequest)
	if restoreResponse.Outcome != Completed || len(restoreResponse.Result.Actions) != 2 {
		t.Fatalf("💣 the confirmed restore did not finish: %+v", restoreResponse)
	}

	if contents, readErr := os.ReadFile(originalPath); readErr != nil || string(contents) != "original contents" {
		t.Errorf("✗ restored contents: %q, %v", contents, readErr)
	}

	occupyingDelete := restoreResponse.Result.Actions[0]
	if contents, readErr := os.ReadFile(filepath.Join(occupyingDelete.TrashPath, occupyingDelete.TrashID)); readErr != nil || string(contents) != "occupying contents" {
		t.Errorf("✗ the occupant is not in trash: %q, %v", contents, readErr)
	}

	if !t.Failed() {
		t.Log("✓ a decoded occupant confirms the replacement of exactly that item")
	}
}

// TestForegroundRestore verifies invariant #9: Foreground restore.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With a listening notifier and the setting that keeps command-line actions
// from it, a confirmed restore saves a pending delete for the protected item
// at the original path, and a delete of another protected item, which arrives
// with the command-line mark, is then saved pending. The first ID that the
// notifier receives is the ID of that second delete.
func TestForegroundRestore(t *testing.T) {
	home := prepareHome(t)
	writeReviewRules(t, home)

	service := OperationService{}
	originalPath := writeServiceFile(t, filepath.Join(home, "original"), "original contents")
	otherPath := writeServiceFile(t, filepath.Join(home, "other"), "other contents")

	deleteResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: originalPath, Reason: "remove"})
	if deleteResponse.Outcome != Completed {
		t.Fatalf("💣 no completed delete to restore: %+v", deleteResponse)
	}

	writeServiceFile(t, originalPath, "occupying contents")
	writeReviewRules(t, home, originalPath, otherPath)

	configPath := filepath.Join(home, config.Directory, config.Filename)

	document, err := os.ReadFile(configPath)
	if err == nil {
		err = os.WriteFile(configPath, append(document, []byte("cli-no-notify = true\n")...), 0o600)
	}

	if err != nil {
		t.Fatalf("💣 notification setting: %v", err)
	}

	listener, err := notify.Listen(t.Context(), home)
	if err != nil {
		t.Fatalf("💣 no listening notifier: %v", err)
	}

	questionResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Restore, ID: "1"})
	if questionResponse.Result.Confirmation == nil {
		t.Fatalf("💣 no question to confirm: %+v", questionResponse)
	}

	blockedResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Restore, ID: "1", Confirmed: true, ConfirmedOccupant: questionResponse.Result.Confirmation.Occupant})
	if blockedResponse.Outcome != Pending || len(blockedResponse.Result.Actions) != 1 {
		t.Fatalf("💣 no pending delete of the occupant: %+v", blockedResponse)
	}

	unrelatedResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: otherPath, Reason: "remove", CLI: true})
	if unrelatedResponse.Outcome != Pending || len(unrelatedResponse.Result.Actions) != 1 {
		t.Fatalf("💣 no pending delete of the other item: %+v", unrelatedResponse)
	}

	receivedIDs := make(chan int64, 1)
	go receivePushedID(listener, receivedIDs)

	select {
	case receivedID := <-receivedIDs:
		if receivedID != unrelatedResponse.Result.Actions[0].ID || receivedID == blockedResponse.Result.Actions[0].ID {
			t.Errorf("✗ first pushed ID %d, want %d and not %d", receivedID, unrelatedResponse.Result.Actions[0].ID, blockedResponse.Result.Actions[0].ID)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("✗ the other request's pending action was not pushed")
	}

	if err = listener.Close(); err != nil {
		t.Errorf("✗ close the listener: %v", err)
	}

	if !t.Failed() {
		t.Log("✓ a foreground restore pushes nothing for its own pending delete")
	}
}

// writeReviewRules writes the supplied review patterns and a trash path into the
// configuration under the test home.
// Test class: Core: Helper.
func writeReviewRules(t *testing.T, home string, patterns ...string) {
	t.Helper()

	configDirectory := filepath.Join(home, config.Directory)
	if err := os.MkdirAll(configDirectory, 0o700); err != nil {
		t.Fatalf("💣 configuration directory: %v", err)
	}

	quotedPatterns := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		quotedPatterns = append(quotedPatterns, strconv.Quote(pattern))
	}

	document := fmt.Sprintf("trash-path = %q\nrequire-review = [%s]\n", filepath.Join(home, "trash"), strings.Join(quotedPatterns, ", "))
	if err := os.WriteFile(filepath.Join(configDirectory, config.Filename), []byte(document), 0o600); err != nil {
		t.Fatalf("💣 review configuration: %v", err)
	}
}

// rejectRestoreRecording installs a trigger in the test history database that rejects
// updates to restored status.
func rejectRestoreRecording(t *testing.T, home string) {
	t.Helper()

	database, err := sql.Open("sqlite", filepath.Join(home, config.Directory, config.Database))
	if err != nil {
		t.Fatalf("💣 fixture history: %v", err)
	}

	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("✗ close fixture history: %v", err)
		}
	})

	if _, err := database.ExecContext(t.Context(), `CREATE TRIGGER reject_restore BEFORE UPDATE ON actions WHEN NEW.status=4 BEGIN SELECT RAISE(FAIL,'restore recording rejected'); END`); err != nil {
		t.Fatalf("💣 recording failure fixture: %v", err)
	}
}

// prepareHome points the home directory at a new temporary directory and
// returns that directory's resolved path, which is the form that history
// records.
func prepareHome(t *testing.T) string {
	t.Helper()

	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 resolve the home directory: %v", err)
	}

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	return home
}

// writeServiceFile writes the contents to the path and returns the path.
func writeServiceFile(t *testing.T, path, contents string) string {
	t.Helper()

	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("💣 write %q: %v", path, err)
	}

	return path
}

// receivePushedID sends the next ID that the listener receives. It sends zero
// when the listener fails.
func receivePushedID(listener *notify.Listener, receivedIDs chan<- int64) {
	receivedID, err := listener.Receive()
	if err != nil {
		receivedID = 0
	}

	receivedIDs <- receivedID
}
