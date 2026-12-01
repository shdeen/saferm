package saferm

// Invariants tested:
//  1. Recoverable replacement: Restore records the occupant's delete before returning the original item.
//  2. Reviewed replacement: An occupant requiring approval leaves the original restore unchanged.
//  3. Occupant types: Replacement retains directories and symbolic links as recoverable items.
//  4. Linked approval: A delete approval runs an unprotected move, while combined consent approves both named actions.
//  5. Linked denial: Denying a blocker denies its move with a retained diagnostic and no file changes.
//  6. Move replacement: Each replacement preserves its occupant under an independently reviewed delete before moving the source.
//  7. Replacement consent: Replacing an occupant requires confirmation or force. A move to a free path requires neither consent nor an occupying delete.
//  8. Independent replacements: Separate moves to one destination retain separate occupying deletes. Approving one replaces the occupant that both were requested for, and the other is then refused because the destination holds another item.
//  9. Protected requests: A delete or move waits for approval when a pattern protects its source, a directory above the source, or an item inside the source, and it records the first listed pattern that protects the source, or else an item inside it.
//  10. Unfollowed links: A symbolic link inside a deleted directory is judged as a link, and the item it points to is neither tested nor changed.
//  11. Directory destinations: A file moved to an existing directory lands inside it under the file's own name, and that recorded path serves the transfer, a collision, an approval, and a later restore.
//  12. Approval status: Only operations requiring a separate decision are pending.
//  13. Request notifications: Creating a pending request pushes its saved identity once.
//  14. Malformed rules: While the list holds a malformed pattern, every delete and move is saved pending, and the request returns an error that names the pattern.
//  15. Notification preference: A pending action is pushed to the notifier unless the command line saved it while cli-no-notify is set, or it is the occupying delete of a foreground restore.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/store"
)

// TestRestorePreservesOccupant verifies invariant #1: Recoverable replacement.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Confirmed restoration of a deleted or moved file returns the original bytes
// and preserves the occupant under its own completed, recoverable delete.
func TestRestorePreservesOccupant(t *testing.T) {
	for _, originalType := range []string{Delete, Move} {
		t.Run(originalType, func(t *testing.T) {
			home := configuredHome(t, 30)
			source := filepath.Join(home, "source")
			writeFile(t, source, "original contents")
			original := performAction(t, Request{Command: originalType, Source: source, Destination: filepath.Join(home, "destination"), Reason: "retain original"})
			writeFile(t, source, "occupying contents")

			result, err := runConfirmed(t, Request{Command: Restore, ID: strconv.FormatInt(original.ID, 10)})
			if err != nil || len(result.Actions) != 2 {
				t.Errorf("✗ %s restore must return occupant delete and restored original: %+v, %v", originalType, result, err)

				return
			}

			deleted, restored := result.Actions[0], result.Actions[1]
			if deleted.ID == original.ID || deleted.Type != Delete || deleted.Status != store.Completed || deleted.Source != original.Source || !strings.Contains(deleted.Reason, strconv.FormatInt(original.ID, 10)) {
				t.Errorf("✗ occupant delete: %+v", deleted)
			}

			if restored.ID != original.ID || restored.Status != store.Restored || restored.InProgress {
				t.Errorf("✗ restored original: %+v", restored)
			}

			assertFile(t, source, "original contents")
			assertFile(t, filepath.Join(home, "trash", deleted.TrashID), "occupying contents")

			recorded := performAction(t, Request{Command: View, ID: strconv.FormatInt(deleted.ID, 10)})
			if !reflect.DeepEqual(deleted, recorded) {
				t.Errorf("✗ occupant delete was not recorded: %+v", recorded)
			}

			if !t.Failed() {
				t.Log("✓ restore case preserves its required outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ restore preserves both items and records the occupying delete")
	}
}

// TestRestoreRequiresOccupantReview verifies invariant #2: Reviewed replacement.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Force and explicit consent both respect review of the occupant. The error
// carries the pending delete's ID and its review rule. The original record and
// bytes remain unchanged, and approving the delete restores nothing by itself:
// the original stays as it was until a separate restore.
func TestRestoreRequiresOccupantReview(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run("force="+strconv.FormatBool(force), func(t *testing.T) {
			home := configuredHome(t, 30)
			source := filepath.Join(home, "source")
			writeFile(t, source, "original contents")
			original := performAction(t, Request{Command: Delete, Source: source, Reason: "retain original"})
			writeFile(t, source, "occupying contents")
			writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", filepath.Join(home, "trash"), source))

			result, err := runConfirmed(t, Request{Command: Restore, ID: strconv.FormatInt(original.ID, 10), Force: force})
			if !errors.Is(err, errs.ErrRestorePending) || len(result.Actions) != 1 || result.Actions[0].Type != Delete || result.Actions[0].Status != store.Pending {
				t.Errorf("✗ protected occupant must await review: %+v, %v", result, err)

				return
			}

			deleted := result.Actions[0]

			pendingMessage := fmt.Sprintf(strings.ReplaceAll(appstrings.Text("error.restorePendingDetail"), "%w", errs.ErrRestorePending.Error()), deleted.ID, deleted.ReviewRule)
			if deleted.ReviewRule != source || err.Error() != pendingMessage {
				t.Errorf("✗ pending restore did not render its complete catalog message: %v", err)
			}

			recorded := performAction(t, Request{Command: View, ID: strconv.FormatInt(original.ID, 10)})
			if !reflect.DeepEqual(recorded, original) {
				t.Errorf("✗ pending occupant changed original action: %+v", recorded)
			}

			assertFile(t, source, "occupying contents")
			assertFile(t, filepath.Join(home, "trash", original.TrashID), "original contents")
			performAction(t, Request{Command: Dispose, ID: strconv.FormatInt(deleted.ID, 10), Decision: store.ApproveDecision})
			assertAbsent(t, source)

			if unrestored := performAction(t, Request{Command: View, ID: strconv.FormatInt(original.ID, 10)}); !reflect.DeepEqual(unrestored, original) {
				t.Errorf("✗ approving the occupying delete changed the original: %+v", unrestored)
			}

			restored := performAction(t, Request{Command: Restore, ID: strconv.FormatInt(original.ID, 10)})
			if restored.Status != store.Restored {
				t.Errorf("✗ original could not be restored after approval: %+v", restored)
			}

			assertFile(t, source, "original contents")
			assertFile(t, filepath.Join(home, "trash", deleted.TrashID), "occupying contents")

			if !t.Failed() {
				t.Log("✓ restore case preserves its required outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ review leaves the original restore available until the occupant is approved")
	}
}

// TestRestoreOccupantTypes verifies invariant #3: Occupant types.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// A directory retains nested contents; a live or dangling link retains its
// literal target. Each occupying delete can subsequently be restored, and link
// targets remain untouched throughout both operations.
func TestRestoreOccupantTypes(t *testing.T) {
	for _, occupantType := range []string{"directory", "symlink", "dangling symlink"} {
		t.Run(occupantType, func(t *testing.T) {
			home := configuredHome(t, 30)
			source := filepath.Join(home, "source")
			writeFile(t, source, "original contents")
			original := performAction(t, Request{Command: Delete, Source: source, Reason: "retain original"})

			target := filepath.Join(home, "target")
			if occupantType == "directory" {
				writeFile(t, filepath.Join(source, "nested", "file"), "occupying contents")
			} else {
				if occupantType == "symlink" {
					writeFile(t, target, "link target contents")
				}

				if err := os.Symlink(target, source); err != nil {
					t.Fatalf("💣 occupying symbolic link: %v", err)
				}
			}

			result, err := runConfirmed(t, Request{Command: Restore, ID: strconv.FormatInt(original.ID, 10)})
			if err != nil || len(result.Actions) != 2 {
				t.Errorf("✗ %s replacement: %+v, %v", occupantType, result, err)

				return
			}

			assertFile(t, source, "original contents")

			deleted := result.Actions[0]
			trashItem := filepath.Join(home, "trash", deleted.TrashID)
			assertOccupantType(t, trashItem, target, occupantType)
			performAction(t, Request{Command: Delete, Source: source, Reason: "retain original again"})

			recovered := performAction(t, Request{Command: Restore, ID: strconv.FormatInt(deleted.ID, 10)})
			if recovered.Status != store.Restored {
				t.Errorf("✗ occupying delete cannot be restored: %+v", recovered)
			}

			assertOccupantType(t, source, target, occupantType)

			if !t.Failed() {
				t.Log("✓ restore case preserves its required outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ directories and symbolic links survive replacement and remain restorable")
	}
}

// TestLinkedApproval verifies invariant #4: Linked approval.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Direct delete approval automatically executes only an unprotected move.
// Combined consent names both IDs and the occupant path, changes nothing before
// consent, and then approves both named actions exactly once, even when the
// source requires review. Results contain each changed action once, in its final
// persisted state, and later decisions on a resolved move are refused.
func TestLinkedApproval(t *testing.T) {
	for _, protected := range []bool{false, true} {
		for _, combined := range []bool{false, true} {
			t.Run(fmt.Sprintf("protected=%t/combined=%t", protected, combined), func(t *testing.T) {
				home, moved, deleted := pendingPair(t, protected)

				request := Request{Command: Dispose, ID: strconv.FormatInt(deleted.ID, 10), Decision: store.ApproveDecision}
				if combined {
					request.ID = strconv.FormatInt(moved.ID, 10)

					question, err := Run(t.Context(), &request)
					if !errors.Is(err, errs.ErrConfirmation) || question.Confirmation == nil {
						t.Errorf("✗ blocked move did not ask for consent: %+v, %v", question, err)
					} else if question.Confirmation.MoveID != moved.ID || question.Confirmation.BlockerID != deleted.ID || question.Confirmation.Path != deleted.Source || question.Confirmation.Prompt != appstrings.Text("prompt.blockedApprove") || question.Confirmation.DefaultYes {
						t.Errorf("✗ combined question lacks the named actions and path: %+v", question.Confirmation)
					}

					assertRecorded(t, moved, deleted)
					assertFile(t, moved.Source, "moving contents")
					assertFile(t, deleted.Source, "occupying contents")

					request.Confirmed = true
				}

				result, err := Run(t.Context(), &request)
				if err != nil {
					t.Errorf("✗ linked approval failed: %+v, %v", result, err)
				}

				assertUniqueResults(t, result)

				affectedIDs := map[int64]bool{deleted.ID: true}
				if !protected || combined {
					affectedIDs[moved.ID] = true
				}

				for _, action := range result.Actions {
					if !affectedIDs[action.ID] {
						t.Errorf("✗ unrelated action returned: %+v", action)
					}

					delete(affectedIDs, action.ID)
				}

				if len(affectedIDs) != 0 {
					t.Errorf("✗ affected actions missing from result: %v", affectedIDs)
				}

				assertFile(t, filepath.Join(home, "trash", deleted.TrashID), "occupying contents")
				storedMove := performAction(t, Request{Command: View, ID: strconv.FormatInt(moved.ID, 10)})

				storedDelete := performAction(t, Request{Command: View, ID: strconv.FormatInt(deleted.ID, 10)})
				if storedDelete.Status != store.Completed || storedDelete.Decision != store.ApproveDecision || storedDelete.ResolvedAt.IsZero() {
					t.Errorf("✗ blocker was not approved: %+v", storedDelete)
				}

				if protected && !combined {
					if !reflect.DeepEqual(storedMove, moved) {
						t.Errorf("✗ direct delete approval changed a protected source: %+v", storedMove)
					}

					assertFile(t, moved.Source, "moving contents")
					assertAbsent(t, moved.Destination)
					storedMove = performAction(t, Request{Command: Dispose, ID: strconv.FormatInt(moved.ID, 10), Decision: store.ApproveDecision})
				}

				if storedMove.Status != store.Completed || storedMove.Decision != store.ApproveDecision || storedMove.ResolvedAt.IsZero() || storedMove.BlockerID != deleted.ID {
					t.Errorf("✗ linked move did not complete: %+v", storedMove)
				}

				assertFile(t, moved.Destination, "moving contents")
				assertAbsent(t, moved.Source)

				_, err = Run(t.Context(), &Request{Command: Dispose, ID: strconv.FormatInt(moved.ID, 10), Decision: store.ApproveDecision, Confirmed: true})
				if !errors.Is(err, errs.ErrActionResolved) {
					t.Errorf("✗ resolved move accepted another decision: %v", err)
				}

				if !t.Failed() {
					t.Log("✓ approval respects independent review and combined consent")
				}
			})
		}
	}

	if !t.Failed() {
		t.Log("✓ linked approvals preserve both items and execute each move once")
	}
}

// TestLinkedDenial verifies invariant #5: Linked denial.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Direct blocker denial and confirmed combined denial close both records,
// retain earlier diagnostics, and append the blocker's ID and denial outcome.
// Before combined consent, neither record nor either file changes.
func TestLinkedDenial(t *testing.T) {
	for _, combined := range []bool{false, true} {
		t.Run("combined="+strconv.FormatBool(combined), func(t *testing.T) {
			_, moved, deleted := pendingPair(t, true)

			request := Request{Command: Dispose, ID: strconv.FormatInt(deleted.ID, 10), Decision: store.DenyDecision}
			if combined {
				request.ID = strconv.FormatInt(moved.ID, 10)

				question, err := Run(t.Context(), &request)
				if !errors.Is(err, errs.ErrConfirmation) || question.Confirmation == nil {
					t.Errorf("✗ blocked denial did not ask: %+v, %v", question, err)
				} else if question.Confirmation.MoveID != moved.ID || question.Confirmation.BlockerID != deleted.ID || question.Confirmation.Path != deleted.Source || question.Confirmation.Prompt != appstrings.Text("prompt.blockedDeny") || question.Confirmation.DefaultYes {
					t.Errorf("✗ denial question lacks action context: %+v", question.Confirmation)
				}

				assertRecorded(t, moved, deleted)

				request.Confirmed = true
			}

			result, err := Run(t.Context(), &request)
			if err != nil || len(result.Actions) != 2 {
				t.Errorf("✗ denial must return both changed actions: %+v, %v", result, err)
			}

			assertUniqueResults(t, result)
			storedMove := performAction(t, Request{Command: View, ID: strconv.FormatInt(moved.ID, 10)})

			storedDelete := performAction(t, Request{Command: View, ID: strconv.FormatInt(deleted.ID, 10)})
			for _, action := range []store.Action{storedMove, storedDelete} {
				if action.Status != store.Denied || action.Decision != store.DenyDecision || action.ResolvedAt.IsZero() || action.InProgress {
					t.Errorf("✗ denied action remains unresolved: %+v", action)
				}
			}

			if !strings.HasPrefix(storedMove.Failure, moved.Failure+"\n") || !strings.Contains(storedMove.Failure, fmt.Sprintf(strings.ReplaceAll(appstrings.Text("diagnostic.blockerDenied"), "%w", appstrings.Text("error.blockerDenied")), deleted.ID)) {
				t.Errorf("✗ blocker denial lost diagnostic history: %+v", storedMove)
			}

			assertFile(t, moved.Source, "moving contents")
			assertFile(t, deleted.Source, "occupying contents")

			if !t.Failed() {
				t.Log("✓ linked denial closes both records without transferring files")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ direct and combined denials retain diagnostic history")
	}
}

// TestMoveReplacement verifies invariant #6: Move replacement.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Each source/destination review combination saves an ordered move/delete pair
// with independent review causes and copied request metadata. Force skips only
// the question. Files remain intact until authorized, and only pending actions
// send notifications, with the occupying delete before its move.
func TestMoveReplacement(t *testing.T) {
	for _, sourceReview := range []bool{false, true} {
		for _, occupantReview := range []bool{false, true} {
			t.Run(fmt.Sprintf("source=%t/occupant=%t", sourceReview, occupantReview), func(t *testing.T) {
				homeDirectory := configuredHome(t, 30)

				home, err := filepath.EvalSymlinks(homeDirectory)
				if err != nil {
					t.Fatalf("💣 resolve fixture home: %v", err)
				}

				source, destination := filepath.Join(home, "source"), filepath.Join(home, "destination")
				writeFile(t, source, "moving contents")
				writeFile(t, destination, "occupying contents")

				reviewPaths := []string{}
				if sourceReview {
					reviewPaths = append(reviewPaths, source)
				}

				if occupantReview {
					reviewPaths = append(reviewPaths, destination)
				}

				reviewDocument, err := json.Marshal(reviewPaths)
				if err != nil {
					t.Fatalf("💣 review configuration: %v", err)
				}

				writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = %s\n", filepath.Join(home, "trash"), reviewDocument))
				listener := notificationReceiver(t, home)
				request := Request{Command: Move, Source: source, Destination: destination, Reason: "replace", Requester: "Agent", Description: "retain both", Force: true}

				result, err := Run(t.Context(), &request)
				if err != nil || len(result.Actions) != 2 {
					t.Errorf("✗ replacement did not return its pair: %+v, %v", result, err)

					return
				}

				moved, deleted := result.Actions[0], result.Actions[1]
				if moved.ID <= 0 || moved.ID >= deleted.ID || moved.BlockerID != deleted.ID || moved.Type != Move || deleted.Type != Delete || deleted.Source != destination {
					t.Errorf("✗ pair identity and order: %+v", result)
				}

				for _, action := range result.Actions {
					if action.Reason != request.Reason || action.Requester != request.Requester || action.Description != request.Description {
						t.Errorf("✗ request metadata lost: %+v", action)
					}
				}

				if (moved.ReviewRule != "") != sourceReview || (deleted.ReviewRule != "") != occupantReview || deleted.BlockerID != 0 {
					t.Errorf("✗ review causes were not independent: %+v", result)
				}

				pendingIDs := []int64{}

				if occupantReview {
					if deleted.Status != store.Pending || moved.Status != store.Pending {
						t.Errorf("✗ reviewed occupant did not hold both actions: %+v", result)
					}

					assertFile(t, source, "moving contents")
					assertFile(t, destination, "occupying contents")

					pendingIDs = append(pendingIDs, deleted.ID)
				} else {
					if deleted.Status != store.Completed || deleted.ResolvedAt.IsZero() {
						t.Errorf("✗ unreviewed delete did not complete: %+v", deleted)
					}

					assertFile(t, filepath.Join(home, "trash", deleted.TrashID), "occupying contents")
				}

				if sourceReview || occupantReview {
					pendingIDs = append(pendingIDs, moved.ID)
					if moved.Status != store.Pending {
						t.Errorf("✗ pending cause did not retain move: %+v", moved)
					}
				} else if moved.Status != store.Completed {
					t.Errorf("✗ unprotected move did not complete: %+v", moved)
				}

				assertActionNotifications(t, listener, pendingIDs)
				assertUniqueResults(t, result)

				if occupantReview {
					_, err = Run(t.Context(), &Request{Command: Dispose, ID: strconv.FormatInt(deleted.ID, 10), Decision: store.ApproveDecision})
					if err != nil {
						t.Errorf("✗ occupying approval failed: %v", err)
					}
				}

				if sourceReview {
					performAction(t, Request{Command: Dispose, ID: strconv.FormatInt(moved.ID, 10), Decision: store.ApproveDecision})
				}

				assertFile(t, destination, "moving contents")
				assertAbsent(t, source)
				assertFile(t, filepath.Join(home, "trash", deleted.TrashID), "occupying contents")
				assertActionNotifications(t, listener, nil)

				if !t.Failed() {
					t.Log("✓ replacement preserves contents and independent reviews")
				}
			})
		}
	}

	if !t.Failed() {
		t.Log("✓ all four review combinations preserve their required outcomes")
	}
}

// TestMoveConsent verifies invariant #7: Replacement consent.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Moving to an occupied path asks about that exact path, defaults to no, and
// leaves both files and history unchanged. Confirmation and force each save the
// occupant in a separate completed delete and complete the move. Moving to a
// free path with no explicit trash setting completes without a question or a
// linked delete.
func TestMoveConsent(t *testing.T) {
	for _, consent := range []string{"free path", "confirmed", "forced"} {
		t.Run(consent, func(t *testing.T) {
			homeDirectory := configuredHome(t, 30)

			home, err := filepath.EvalSymlinks(homeDirectory)
			if err != nil {
				t.Fatalf("💣 resolve fixture home: %v", err)
			}

			source, destination := filepath.Join(home, "source"), filepath.Join(home, "destination")
			writeFile(t, source, "moving contents")

			request := Request{Command: Move, Source: source, Destination: destination, Reason: "replace", Force: consent == "forced"}

			switch consent {
			case "free path":
				writeConfig(t, home, "require-review = []\n")
			case "forced":
				writeFile(t, destination, "occupying contents")
			case "confirmed":
				writeFile(t, destination, "occupying contents")

				question, err := Run(t.Context(), &request)
				if !errors.Is(err, errs.ErrConfirmation) || question.Confirmation == nil {
					t.Errorf("✗ occupied move did not ask: %+v, %v", question, err)
				} else if question.Confirmation.Path != destination || question.Confirmation.DefaultYes || question.Confirmation.Prompt != appstrings.Text("prompt.moveOverwrite") {
					t.Errorf("✗ invalid replacement question: %+v", question.Confirmation)
				}

				assertFile(t, source, "moving contents")
				assertFile(t, destination, "occupying contents")

				history, err := Run(t.Context(), &Request{Command: List})
				if err != nil || len(history.Actions) != 0 {
					t.Errorf("✗ question changed history: %+v, %v", history, err)
				}

				request.Confirmed = true
				if question.Confirmation != nil {
					request.ConfirmedOccupant = question.Confirmation.Occupant
				}
			}

			result, err := Run(t.Context(), &request)
			if err != nil || result.Confirmation != nil || len(result.Actions) == 0 || result.Actions[0].Type != Move || result.Actions[0].Status != store.Completed {
				t.Errorf("✗ permitted move failed: %+v, %v", result, err)
			}

			if consent != "free path" {
				if len(result.Actions) != 2 || result.Actions[1].Type != Delete || result.Actions[1].Status != store.Completed {
					t.Errorf("✗ occupying delete omitted: %+v", result)
				} else {
					assertFile(t, filepath.Join(home, "trash", result.Actions[1].TrashID), "occupying contents")
					assertRecorded(t, result.Actions...)
				}
			} else if len(result.Actions) != 1 || result.Actions[0].BlockerID != 0 {
				t.Errorf("✗ ordinary move created an unnecessary pair: %+v", result)
			}

			assertFile(t, destination, "moving contents")
			assertAbsent(t, source)

			if !t.Failed() {
				t.Log("✓ move consent applies only to an occupying item")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ consent and trash requirements follow actual replacement")
	}
}

// TestIndependentMoves verifies invariant #8: Independent replacements.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Two replacing moves to one protected destination create distinct pending
// deletes of the same occupant. In either order, approving the first delete
// puts the occupant in trash and that pair's source at the destination.
// Approving the other delete then returns the changed-item error: the
// destination keeps the first pair's contents, the other source stays, and
// both actions of the other pair stay pending.
func TestIndependentMoves(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run("reverse="+strconv.FormatBool(reverse), func(t *testing.T) {
			homeDirectory := configuredHome(t, 30)

			home, err := filepath.EvalSymlinks(homeDirectory)
			if err != nil {
				t.Fatalf("💣 resolve fixture home: %v", err)
			}

			destination := filepath.Join(home, "destination")
			writeFile(t, destination, "original occupant")
			writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", filepath.Join(home, "trash"), destination))

			pairs := make([]Result, 0, 2)

			for _, name := range []string{"first", "second"} {
				source := filepath.Join(home, name)
				writeFile(t, source, name)

				result, err := Run(t.Context(), &Request{Command: Move, Source: source, Destination: destination, Reason: "replace", Force: true})
				if err != nil || len(result.Actions) != 2 {
					t.Errorf("✗ independent pair missing: %+v, %v", result, err)

					return
				}

				pairs = append(pairs, result)
			}

			if pairs[0].Actions[1].ID == pairs[1].Actions[1].ID || pairs[0].Actions[1].TrashID == pairs[1].Actions[1].TrashID {
				t.Errorf("✗ requests share an occupying delete: %+v", pairs)
			}

			order := []int{0, 1}
			if reverse {
				order = []int{1, 0}
			}

			approvedMove, approvedDelete := pairs[order[0]].Actions[0], pairs[order[0]].Actions[1]

			result, err := Run(t.Context(), &Request{Command: Dispose, ID: strconv.FormatInt(approvedDelete.ID, 10), Decision: store.ApproveDecision})
			if err != nil || len(result.Actions) != 2 {
				t.Errorf("✗ pair did not complete: %+v, %v", result, err)
			}

			assertUniqueResults(t, result)
			assertFile(t, filepath.Join(home, "trash", approvedDelete.TrashID), "original occupant")
			assertFile(t, destination, filepath.Base(approvedMove.Source))
			assertAbsent(t, approvedMove.Source)

			waitingMove, waitingDelete := pairs[order[1]].Actions[0], pairs[order[1]].Actions[1]

			refused, err := Run(t.Context(), &Request{Command: Dispose, ID: strconv.FormatInt(waitingDelete.ID, 10), Decision: store.ApproveDecision})
			if !errors.Is(err, errs.ErrFileChanged) {
				t.Errorf("✗ approval for an occupant that was replaced: %+v, %v", refused, err)
			}

			assertFile(t, destination, filepath.Base(approvedMove.Source))
			assertFile(t, waitingMove.Source, filepath.Base(waitingMove.Source))
			assertAbsent(t, filepath.Join(home, "trash", waitingDelete.TrashID))
			assertRecorded(t, waitingMove, waitingDelete)

			if !t.Failed() {
				t.Log("✓ an independent replacement applies only to the occupant of its request")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ either approval order replaces the requested occupant once")
	}
}

// TestProtectedRequests verifies invariant #9: Protected requests.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Each case configures its patterns, creates its files and directories under
// the home directory, and submits one delete or move. The request must be
// pending and record the listed pattern. Every file must keep its contents,
// every directory must remain, and a move's destination must stay empty.
func TestProtectedRequests(t *testing.T) {
	for _, example := range []struct {
		name         string
		patterns     []string
		files        []string
		directories  []string
		command      string
		source       string
		destination  string
		recordedRule string
	}{
		{"file under a protected directory", []string{"~/vault/"}, []string{"vault/deep/file"}, nil, Delete, "vault/deep/file", "", "~/vault/"},
		{"name pattern listed first", []string{"*.pem", "~/vault/"}, []string{"vault/key.pem"}, nil, Delete, "vault/key.pem", "", "*.pem"},
		{"path pattern listed first", []string{"~/vault/", "*.pem"}, []string{"vault/key.pem"}, nil, Delete, "vault/key.pem", "", "~/vault/"},
		{"two patterns match one name", []string{"*.txt", "notes*"}, []string{"notes.txt"}, nil, Delete, "notes.txt", "", "*.txt"},
		{"directory that holds a protected directory", []string{".git/"}, []string{"proj/.git/config"}, nil, Delete, "proj", "", ".git/"},
		{"first listed pattern among the contents", []string{"*.pem", ".git/"}, []string{"proj/.git/config", "proj/deep/key.pem"}, nil, Delete, "proj", "", "*.pem"},
		{"move of a directory with protected contents", []string{".git/"}, []string{"proj/.git/config"}, []string{"archive"}, Move, "proj", "archive/proj", ".git/"},
		{"empty directory matched together with its contents", []string{"~/box/**"}, nil, []string{"box"}, Delete, "box", "", "~/box/**"},
	} {
		t.Run(example.name, func(t *testing.T) {
			home := isolateHome(t)

			reviewDocument, err := json.Marshal(example.patterns)
			if err != nil {
				t.Fatalf("💣 review configuration: %v", err)
			}

			writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = %s\n", filepath.Join(home, "trash"), reviewDocument))

			for _, file := range example.files {
				writeFile(t, filepath.Join(home, filepath.FromSlash(file)), "contents of "+file)
			}

			for _, directory := range example.directories {
				if err := os.MkdirAll(filepath.Join(home, directory), 0o700); err != nil {
					t.Fatalf("💣 fixture directory: %v", err)
				}
			}

			request := Request{Command: example.command, Source: filepath.Join(home, filepath.FromSlash(example.source)), Reason: "review"}
			if example.destination != "" {
				request.Destination = filepath.Join(home, filepath.FromSlash(example.destination))
			}

			action := performAction(t, request)
			if action.Status != store.Pending || action.ReviewRule != example.recordedRule {
				t.Errorf("✗ pending record: %+v", action)
			}

			for _, file := range example.files {
				assertFile(t, filepath.Join(home, filepath.FromSlash(file)), "contents of "+file)
			}

			for _, directory := range example.directories {
				if directoryInfo, err := os.Stat(filepath.Join(home, directory)); err != nil || !directoryInfo.IsDir() {
					t.Errorf("✗ directory %q changed: %v", directory, err)
				}
			}

			if example.destination != "" {
				assertAbsent(t, request.Destination)
			}

			if !t.Failed() {
				t.Log("✓ the request waits and records its pattern")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ protected sources, parents, and contents wait for approval")
	}
}

// TestUnfollowedLinks verifies invariant #10: Unfollowed links.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// With the pattern ".git/", the directory linker holds only the link ref,
// which points to a project that holds a .git directory. Deleting linker
// completes and records no pattern. linker is gone, its trash item holds ref
// as a link, and the project keeps its contents.
func TestUnfollowedLinks(t *testing.T) {
	home := isolateHome(t)
	writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [\".git/\"]\n", filepath.Join(home, "trash")))

	project := filepath.Join(home, "proj")
	linker := filepath.Join(home, "linker")
	writeFile(t, filepath.Join(project, ".git", "config"), "git data")

	if err := os.Mkdir(linker, 0o700); err != nil {
		t.Fatalf("💣 fixture directory: %v", err)
	}

	if err := os.Symlink(project, filepath.Join(linker, "ref")); err != nil {
		t.Fatalf("💣 fixture link: %v", err)
	}

	action := performAction(t, Request{Command: Delete, Source: linker, Reason: "remove links"})
	if action.Status != store.Completed || action.ReviewRule != "" {
		t.Errorf("✗ completed record: %+v", action)
	}

	assertAbsent(t, linker)

	if linkTarget, err := os.Readlink(filepath.Join(home, "trash", action.TrashID, "ref")); err != nil || linkTarget != project {
		t.Errorf("✗ trashed link changed: %q, %v", linkTarget, err)
	}

	assertFile(t, filepath.Join(project, ".git", "config"), "git data")

	if !t.Failed() {
		t.Log("✓ a link inside a deleted directory stays a link")
	}
}

// TestMoveIntoDirectory verifies invariant #11: Directory destinations.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// A file moved to the directory above its own directory, named with a trailing
// separator, and a file moved to a directory named without one, each land
// inside that directory under the file's own name, and the action records that
// path. Restoring each action returns the file to its source. When the
// directory already holds an item of that name, the question names that item
// alone; with force that item goes to trash, its neighbors stay, and the file
// takes its place. A protected file moved to a directory waits with the same
// recorded path, and its approval puts the file there. A file moved to the
// directory that already holds it, and a directory moved into its own
// contents, fail with the overlap error and change neither files nor history.
// A directory and a symbolic link moved to an existing directory each ask
// about that directory itself.
func TestMoveIntoDirectory(t *testing.T) {
	homeDirectory := configuredHome(t, 30)

	home, err := filepath.EvalSymlinks(homeDirectory)
	if err != nil {
		t.Fatalf("💣 resolve fixture home: %v", err)
	}

	folder, neighbor := filepath.Join(home, "shulem"), filepath.Join(home, "shulem", "neighbor.txt")
	deepFile, document := filepath.Join(folder, "deep", "zzz.txt"), filepath.Join(home, "doc.txt")

	writeFile(t, deepFile, "deep contents")
	writeFile(t, document, "document contents")
	writeFile(t, neighbor, "neighbor contents")

	for _, testCase := range []struct{ source, destination, recorded, contents string }{
		{deepFile, folder + string(filepath.Separator), filepath.Join(folder, "zzz.txt"), "deep contents"},
		{document, folder, filepath.Join(folder, "doc.txt"), "document contents"},
	} {
		moved := performAction(t, Request{Command: Move, Source: testCase.source, Destination: testCase.destination, Reason: "file into directory"})
		if moved.Status != store.Completed || moved.Destination != testCase.recorded {
			t.Errorf("✗ recorded destination: %+v; want %q", moved, testCase.recorded)
		}

		assertFile(t, testCase.recorded, testCase.contents)
		assertAbsent(t, testCase.source)

		if restored := performAction(t, Request{Command: Restore, ID: strconv.FormatInt(moved.ID, 10)}); restored.Status != store.Restored || restored.Destination != testCase.recorded {
			t.Errorf("✗ restore did not use the recorded path: %+v", restored)
		}

		assertFile(t, testCase.source, testCase.contents)
		assertAbsent(t, testCase.recorded)
	}

	occupant := filepath.Join(folder, "doc.txt")
	writeFile(t, occupant, "occupying contents")

	request := Request{Command: Move, Source: document, Destination: folder, Reason: "replace one item"}

	question, err := Run(t.Context(), &request)
	if !errors.Is(err, errs.ErrConfirmation) || question.Confirmation == nil || question.Confirmation.Path != occupant {
		t.Errorf("✗ collision did not name the item inside the directory: %+v, %v", question, err)
	}

	request.Force = true

	replaced, err := Run(t.Context(), &request)
	if err != nil || len(replaced.Actions) != 2 || replaced.Actions[0].Destination != occupant || replaced.Actions[1].Source != occupant || replaced.Actions[1].Status != store.Completed {
		t.Errorf("✗ replacement of the item inside the directory: %+v, %v", replaced, err)
	} else {
		assertFile(t, filepath.Join(home, "trash", replaced.Actions[1].TrashID), "occupying contents")
	}

	assertFile(t, occupant, "document contents")
	assertFile(t, neighbor, "neighbor contents")
	assertFile(t, deepFile, "deep contents")

	protected := filepath.Join(home, "protected.txt")
	writeFile(t, protected, "protected contents")
	writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", filepath.Join(home, "trash"), protected))

	pending := performAction(t, Request{Command: Move, Source: protected, Destination: folder, Reason: "reviewed file into directory"})
	if pending.Status != store.Pending || pending.Destination != filepath.Join(folder, "protected.txt") {
		t.Errorf("✗ pending move did not record the path inside the directory: %+v", pending)
	}

	assertFile(t, protected, "protected contents")

	if approved := performAction(t, Request{Command: Dispose, ID: strconv.FormatInt(pending.ID, 10), Decision: store.ApproveDecision}); approved.Status != store.Completed || approved.Destination != pending.Destination {
		t.Errorf("✗ approval did not use the recorded path: %+v", approved)
	}

	assertFile(t, filepath.Join(folder, "protected.txt"), "protected contents")
	assertAbsent(t, protected)

	otherFolder, link := filepath.Join(home, "other"), filepath.Join(home, "link")
	writeFile(t, filepath.Join(otherFolder, "inside.txt"), "other contents")

	if err = os.Symlink(neighbor, link); err != nil {
		t.Fatalf("💣 fixture link: %v", err)
	}

	history, err := Run(t.Context(), &Request{Command: List})
	if err != nil {
		t.Fatalf("💣 inspect history: %v", err)
	}

	for _, overlap := range []Request{
		{Command: Move, Source: deepFile, Destination: filepath.Dir(deepFile), Reason: "file to its own directory"},
		{Command: Move, Source: folder, Destination: filepath.Dir(deepFile), Reason: "directory into its own contents"},
	} {
		if refused, err := Run(t.Context(), &overlap); !errors.Is(err, errs.ErrFileOverlap) || refused.Confirmation != nil || len(refused.Actions) != 0 {
			t.Errorf("✗ %s was not refused as an overlap: %+v, %v", overlap.Reason, refused, err)
		}
	}

	for _, source := range []string{otherFolder, link} {
		question, err = Run(t.Context(), &Request{Command: Move, Source: source, Destination: folder, Reason: "replace the directory"})
		if !errors.Is(err, errs.ErrConfirmation) || question.Confirmation == nil || question.Confirmation.Path != folder {
			t.Errorf("✗ %q moved to a directory did not ask about the directory: %+v, %v", source, question, err)
		}
	}

	if unchanged, err := Run(t.Context(), &Request{Command: List}); err != nil || !reflect.DeepEqual(unchanged.Actions, history.Actions) {
		t.Errorf("✗ refused and unanswered moves changed history: %v", err)
	}

	assertFile(t, deepFile, "deep contents")
	assertFile(t, filepath.Join(otherFolder, "inside.txt"), "other contents")
	assertFile(t, neighbor, "neighbor contents")

	if !t.Failed() {
		t.Log("✓ a file moved to a directory lands inside it, and that path serves every later step")
	}
}

// TestPreparationStatus verifies invariant #12: Approval status.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Preparing an unprotected delete or move leaves its status unset, its rule
// empty, and its claim clear. A matching rule sets the action to pending with
// that rule and no claim. The source retains its contents in both cases.
func TestPreparationStatus(t *testing.T) {
	for _, command := range []string{Delete, Move} {
		home := configuredHome(t, 30)
		source := filepath.Join(home, "source")
		writeFile(t, source, "contents")

		settings, err := config.Load(home)
		if err != nil {
			t.Fatalf("💣 configuration: %v", err)
		}

		request := Request{Command: command, Source: source, Destination: filepath.Join(home, "destination"), Reason: "remove obsolete file"}

		action, _, err := prepareAction(&request, home, &settings)
		if err != nil || action.Status != 0 || action.InProgress || action.ReviewRule != "" {
			t.Errorf("✗ ordinary %s waits for approval: %+v, %v", command, action, err)
		}

		settings.RequireReview = []string{source}

		action, _, err = prepareAction(&request, home, &settings)
		if err != nil || action.Status != store.Pending || action.InProgress || action.ReviewRule != source {
			t.Errorf("✗ protected %s does not await approval: %+v, %v", command, action, err)
		}

		assertFile(t, source, "contents")
	}

	if !t.Failed() {
		t.Log("✓ pending status means approval is required")
	}
}

// TestReviewNotification verifies invariant #13: Request notifications.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Creating a request requiring approval sends its ID to the listening notifier
// after saving history, without transferring the source file.
func TestReviewNotification(t *testing.T) {
	home := configuredHome(t, 30)
	source := filepath.Join(home, "source")
	writeFile(t, source, "contents")
	writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", filepath.Join(home, "trash"), source))

	listener := notificationReceiver(t, home)

	result, err := Run(t.Context(), &Request{Command: Delete, Source: source, Reason: "remove"})
	if err != nil || len(result.Actions) != 1 {
		t.Fatalf("💣 create request: %+v, %v", result, err)
	}

	if err = listener.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("💣 receiver deadline: %v", err)
	}

	connection, err := listener.Accept()
	if err != nil {
		t.Errorf("✗ pending request was not pushed: %v", err)

		return
	}
	defer connection.Close()

	var message struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	if err = json.NewDecoder(connection).Decode(&message); err != nil || message.ID != result.Actions[0].ID || message.Token != "test-token" {
		t.Errorf("✗ incorrect pushed request: %+v, %v", message, err)
	}

	viewed, err := Run(t.Context(), &Request{Command: View, ID: strconv.FormatInt(message.ID, 10)})
	if err != nil || len(viewed.Actions) != 1 || viewed.Actions[0].Status != store.Pending {
		t.Errorf("✗ pushed request not persisted: %+v, %v", viewed, err)
	}

	assertFile(t, source, "contents")

	if !t.Failed() {
		t.Log("✓ pending request pushed after persistence")
	}
}

// TestMalformedRule verifies invariant #14: Malformed rules.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With "*.pem" listed before "[abc", a delete of notes.txt and a delete of
// a.pem each return ErrRuleMalformed naming "[abc" together with one saved
// pending action, which records "[abc" for notes.txt and "*.pem" for a.pem.
// Both files stay in place. A replacing move returns the same error with its
// move and its occupying delete, both saved pending. A replacing restore
// returns it with the pending delete of its occupant.
func TestMalformedRule(t *testing.T) {
	home := configuredHome(t, 30)
	notes, keyFile := filepath.Join(home, "notes.txt"), filepath.Join(home, "a.pem")
	original := filepath.Join(home, "original")

	writeFile(t, notes, "notes")
	writeFile(t, keyFile, "key")
	writeFile(t, original, "original")

	deleted := performAction(t, Request{Command: Delete, Source: original, Reason: "retain original"})
	writeFile(t, original, "occupant")
	writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [\"*.pem\", \"[abc\"]\n", filepath.Join(home, "trash")))

	for _, testCase := range []struct {
		request       Request
		recordedRules []string
	}{
		{Request{Command: Delete, Source: notes, Reason: "remove"}, []string{"[abc"}},
		{Request{Command: Delete, Source: keyFile, Reason: "remove"}, []string{"*.pem"}},
		{Request{Command: Move, Source: notes, Destination: keyFile, Reason: "replace", Force: true}, []string{"[abc", "*.pem"}},
		{Request{Command: Restore, ID: strconv.FormatInt(deleted.ID, 10), Force: true}, []string{"[abc"}},
	} {
		result, err := Run(t.Context(), &testCase.request)
		if err == nil || !errors.Is(err, errs.ErrRuleMalformed) || !strings.Contains(err.Error(), strconv.Quote("[abc")) {
			t.Errorf("✗ %s error: %v", testCase.request.Command, err)
		}

		if len(result.Actions) != len(testCase.recordedRules) {
			t.Errorf("✗ %s actions: %+v", testCase.request.Command, result)

			continue
		}

		for index, action := range result.Actions {
			if action.Status != store.Pending || action.ReviewRule != testCase.recordedRules[index] {
				t.Errorf("✗ %s pending record: %+v", testCase.request.Command, action)
			}
		}

		assertRecorded(t, result.Actions...)
	}

	assertFile(t, notes, "notes")
	assertFile(t, keyFile, "key")
	assertFile(t, original, "occupant")

	if !t.Failed() {
		t.Log("✓ a malformed rule holds every request and is reported with it")
	}
}

// TestNotificationPreference verifies invariant #15: Notification preference.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Three requests each save pending actions: a protected delete, a replacing
// move whose source and occupant are both protected, and a restore onto a
// protected occupant. With cli-no-notify omitted or false, each request pushes
// the ID of every pending action it saved, whether or not the command line
// made it. With cli-no-notify true, the requests from the command line push
// nothing, also when their requester is named "GUI", and the same requests
// from another caller push as before. In every run the saved actions are
// pending under their review rules and every file stays in place. A
// foreground restore from another caller pushes nothing for its pending
// occupying delete under either preference, while a delete from that caller
// still pushes its ID.
func TestNotificationPreference(t *testing.T) {
	for _, preference := range []string{"", "cli-no-notify = false\n", "cli-no-notify = true\n"} {
		for _, fromCommandLine := range []bool{false, true} {
			t.Run(fmt.Sprintf("%q/cli=%t", preference, fromCommandLine), func(t *testing.T) {
				home := configuredHome(t, 30)
				protected, moving, destination, original := filepath.Join(home, "protected"), filepath.Join(home, "moving"), filepath.Join(home, "destination"), filepath.Join(home, "original")

				writeFile(t, original, "original contents")
				deleted := performAction(t, Request{Command: Delete, Source: original, Reason: "retain original"})

				for _, path := range []string{protected, moving, destination, original} {
					writeFile(t, path, "kept contents")
				}

				writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [%q, %q, %q, %q]\n%s", filepath.Join(home, "trash"), protected, moving, destination, original, preference))

				listener := notificationReceiver(t, home)
				isPushed := !fromCommandLine || preference != "cli-no-notify = true\n"

				for _, request := range []Request{
					{Command: Delete, Source: protected, Reason: "remove", Requester: "GUI"},
					{Command: Move, Source: moving, Destination: destination, Reason: "replace", Requester: "GUI", Force: true},
					{Command: Restore, ID: strconv.FormatInt(deleted.ID, 10), Force: true},
				} {
					request.CLI = fromCommandLine

					result, err := Run(t.Context(), &request)
					if (err != nil) != (request.Command == Restore) || (request.Command == Restore && !errors.Is(err, errs.ErrRestorePending)) || len(result.Actions) == 0 {
						t.Errorf("✗ %s: %+v, %v", request.Command, result, err)

						continue
					}

					var pushedIDs []int64

					for _, action := range result.Actions {
						if action.Status != store.Pending || action.ReviewRule == "" {
							t.Errorf("✗ %s saved an action that is not under review: %+v", request.Command, action)
						}

						if isPushed {
							pushedIDs = append([]int64{action.ID}, pushedIDs...)
						}
					}

					assertActionNotifications(t, listener, pushedIDs)
				}

				for _, path := range []string{protected, moving, destination, original} {
					assertFile(t, path, "kept contents")
				}

				if !t.Failed() {
					t.Log("✓ pending actions are pushed as the preference says")
				}
			})
		}
	}

	for _, preference := range []string{"cli-no-notify = false\n", "cli-no-notify = true\n"} {
		t.Run("foreground/"+preference, func(t *testing.T) {
			home := configuredHome(t, 30)
			protected, original := filepath.Join(home, "protected"), filepath.Join(home, "original")

			writeFile(t, original, "original contents")
			deleted := performAction(t, Request{Command: Delete, Source: original, Reason: "retain original"})

			writeFile(t, original, "occupying contents")
			writeFile(t, protected, "protected contents")
			writeConfig(t, home, fmt.Sprintf("trash-path = %q\nrequire-review = [%q, %q]\n%s", filepath.Join(home, "trash"), protected, original, preference))

			listener := notificationReceiver(t, home)

			blocked, err := runConfirmed(t, Request{Command: Restore, ID: strconv.FormatInt(deleted.ID, 10), Foreground: true})
			if !errors.Is(err, errs.ErrRestorePending) || len(blocked.Actions) != 1 || blocked.Actions[0].Status != store.Pending {
				t.Errorf("✗ foreground restore: %+v, %v", blocked, err)
			}

			assertActionNotifications(t, listener, nil)

			pending := performAction(t, Request{Command: Delete, Source: protected, Reason: "remove", Foreground: true})
			assertActionNotifications(t, listener, []int64{pending.ID})
			assertFile(t, original, "occupying contents")
			assertFile(t, protected, "protected contents")

			if !t.Failed() {
				t.Log("✓ a foreground restore keeps only its own occupying delete from the notifier")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ the notification preference applies to the command line alone")
	}
}

// assertOccupantType checks the nested contents of a directory or verifies a
// symbolic link’s target and whether that target should exist.
// Test class: Core: Helper.
func assertOccupantType(t *testing.T, path, target, occupantType string) {
	t.Helper()

	if occupantType == "directory" {
		assertFile(t, filepath.Join(path, "nested", "file"), "occupying contents")

		return
	}

	linkTarget, err := os.Readlink(path)
	if err != nil || linkTarget != target {
		t.Errorf("✗ symbolic link changed: %q, %v", linkTarget, err)
	}

	if occupantType == "symlink" {
		assertFile(t, target, "link target contents")
	} else {
		assertAbsent(t, target)
	}
}

// pendingPair creates the source and occupant in a test home and saves a
// pending move and its occupying delete. It returns the home and both actions,
// with an independent rule on the source when requested.
// Test class: Core: Helper.
func pendingPair(t *testing.T, protected bool) (string, store.Action, store.Action) {
	t.Helper()
	home := configuredHome(t, 30)
	source, destination := filepath.Join(home, "moving", "source"), filepath.Join(home, "occupying", "destination")
	writeFile(t, source, "moving contents")
	writeFile(t, destination, "occupying contents")

	moved := store.Action{Type: Move, Status: store.Pending, Source: source, Destination: destination, Reason: "replace", Operation: Move, Failure: "earlier diagnostic"}
	if protected {
		moved.ReviewRule = source
	}

	deleted := store.Action{Type: Delete, Status: store.Pending, Source: destination, TrashPath: filepath.Join(home, "trash"), TrashID: "occupant", Reason: "replace", Operation: Delete, ReviewRule: destination}
	moved.ObservedSource, deleted.ObservedSource = observeSource(t, source), observeSource(t, destination)

	history, err := store.Open(t.Context(), filepath.Join(home, config.Directory, config.Database))
	if err != nil {
		t.Fatalf("💣 open linked history: %v", err)
	}
	defer history.Close()

	if err = history.CreatePair(t.Context(), &moved, &deleted); err != nil {
		t.Fatalf("💣 save linked fixture: %v", err)
	}

	return home, moved, deleted
}

// observeSource returns the observation of the item at the path, as a request
// for that item records it.
// Test class: Core: Helper.
func observeSource(t *testing.T, path string) *filesystem.ObservedItem {
	t.Helper()

	observed, err := filesystem.ObserveItem(path)
	if err != nil {
		t.Fatalf("💣 observe %q: %v", path, err)
	}

	return &observed
}

// assertRecorded checks complete persisted actions against their earlier states.
// Test class: Core: Helper.
func assertRecorded(t *testing.T, actions ...store.Action) {
	t.Helper()

	for _, action := range actions {
		recorded := performAction(t, Request{Command: View, ID: strconv.FormatInt(action.ID, 10)})
		if !reflect.DeepEqual(recorded, action) {
			t.Errorf("✗ persisted record differs: %+v; expected %+v", recorded, action)
		}
	}
}

// assertUniqueResults checks that each returned ID occurs once in its latest stored state.
// Test class: Core: Helper.
func assertUniqueResults(t *testing.T, result Result) {
	t.Helper()

	actionIDs := make(map[int64]bool)
	for _, action := range result.Actions {
		if actionIDs[action.ID] {
			t.Errorf("✗ repeated result for action %d", action.ID)
		}

		actionIDs[action.ID] = true
		assertRecorded(t, action)
	}
}

// notificationReceiver opens a local TCP listener and publishes its test
// endpoint under the supplied home directory. It returns the listener and
// schedules it to close at test cleanup.
// Test class: Core: Helper.
func notificationReceiver(t *testing.T, home string) *net.TCPListener {
	t.Helper()

	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("💣 notification receiver: %v", err)
	}

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Errorf("✗ close notification receiver: %v", err)
		}
	})

	endpoint, err := json.Marshal(map[string]string{"address": listener.Addr().String(), "token": "test-token"})
	if err != nil {
		t.Fatalf("💣 notification address: %v", err)
	}

	writeFile(t, filepath.Join(home, config.Directory, "notifications.json"), string(endpoint))

	return listener
}

// assertActionNotifications reads notifications from the supplied listener and
// checks that their IDs, order, token, and pending history records match the
// expected actions. It reports a failure on missing or extra messages.
// Test class: Core: Helper.
func assertActionNotifications(t *testing.T, listener *net.TCPListener, actionIDs []int64) {
	t.Helper()

	for _, actionID := range actionIDs {
		if err := listener.SetDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("💣 notification deadline: %v", err)
		}

		connection, err := listener.Accept()
		if err != nil {
			t.Errorf("✗ pending action %d was not notified: %v", actionID, err)

			continue
		}

		if err = connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("💣 notification read deadline: %v", err)
		}

		var message struct {
			ID    int64  `json:"id"`
			Token string `json:"token"`
		}
		if err = json.NewDecoder(connection).Decode(&message); err != nil || message.ID != actionID || message.Token != "test-token" {
			t.Errorf("✗ incorrect pending notification: %+v, %v", message, err)
		}

		if err = connection.Close(); err != nil {
			t.Errorf("✗ close received notification: %v", err)
		}

		recorded := performAction(t, Request{Command: View, ID: strconv.FormatInt(actionID, 10)})
		if recorded.Status != store.Pending {
			t.Errorf("✗ notification preceded a pending saved record: %+v", recorded)
		}
	}

	if err := listener.SetDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatalf("💣 extra notification deadline: %v", err)
	}

	connection, err := listener.Accept()
	if err == nil {
		if closeErr := connection.Close(); closeErr != nil {
			t.Errorf("✗ close unexpected notification: %v", closeErr)
		}

		t.Error("✗ unexpected pending notification")
	} else {
		var timeout net.Error
		if !errors.As(err, &timeout) || !timeout.Timeout() {
			t.Errorf("✗ checking notifications failed: %v", err)
		}
	}
}
