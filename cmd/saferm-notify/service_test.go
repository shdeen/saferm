package main

// Invariants tested:
//  1. Notification content: A notification identifies the operation and filename, with optional requester.
//  2. Notification decisions: Approve and Deny perform the corresponding shared operation without a GUI window.
//  3. Linked decisions: A decision on a move whose occupying delete is pending changes nothing and hands the GUI the move, the decision, and the question.
//  4. Opening the GUI: Review, a click, and a linked decision open the GUI and decide nothing, and a GUI that cannot be opened is logged.
//  5. Launch arguments: The GUI that a response opens receives the action's ID, with the decision and its question for a linked decision, and with the diagnostic and the partial result for a decision that failed.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shdeen/saferm/cmd/saferm-app/desktop"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// The copies of this test program that TestNotificationLaunch runs read these
// environment variables.
const (
	// responseIDVariable names the action whose notification is answered.
	responseIDVariable = "SAFERM_NOTIFY_TEST_RESPONSE_ID"
	// responseActionVariable names the action identifier of the response.
	responseActionVariable = "SAFERM_NOTIFY_TEST_RESPONSE_ACTION"
	// launchRecordVariable names the file that receives the GUI's command line.
	launchRecordVariable = "SAFERM_NOTIFY_TEST_LAUNCH_RECORD"
)

// TestNotificationContent verifies invariant #1: Notification content.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Delete and move notifications show their type and basename. Requester text
// is present only when supplied. The notification carries the operation ID.
func TestNotificationContent(t *testing.T) {
	for _, actionType := range []string{store.DeleteType, store.MoveType} {
		for _, requester := range []string{"", "Agent"} {
			t.Run(actionType+"/requester="+requester, func(t *testing.T) {
				action := store.Action{ID: 42, Type: actionType, Source: filepath.Join("private", "document.txt"), Requester: requester}

				options := requestNotification(&action)
				if options.ID != "42" || !strings.Contains(options.Title, "document.txt") || !strings.Contains(options.Title, appstrings.Text("operation."+actionType)) || options.CategoryID == "" {
					t.Errorf("✗ request is not identifiable: %+v", options)
				}

				if requester == "" && options.Body != "" || requester != "" && !strings.Contains(options.Body, requester) {
					t.Errorf("✗ optional requester: %+v", options)
				}

				if !t.Failed() {
					t.Log("✓ notification metadata is identifiable")
				}
			})
		}
	}

	if !t.Failed() {
		t.Log("✓ notification content and optional requester")
	}
}

// TestNotificationDecisions verifies invariant #2: Notification decisions.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Approve executes a pending request and Deny preserves its file. Each decision
// is saved with the correct resulting status without starting the GUI.
func TestNotificationDecisions(t *testing.T) {
	for _, decision := range []string{store.ApproveDecision, store.DenyDecision} {
		t.Run(decision, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			source := filepath.Join(home, "document.txt")
			if err := os.Mkdir(filepath.Join(home, ".saferm"), 0o700); err != nil {
				t.Fatalf("💣 settings directory: %v", err)
			}

			settings := fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", filepath.Join(home, "trash"), source)
			if err := os.WriteFile(filepath.Join(home, ".saferm", "config.toml"), []byte(settings), 0o600); err != nil {
				t.Fatalf("💣 settings: %v", err)
			}

			if err := os.WriteFile(source, []byte("document contents"), 0o600); err != nil {
				t.Fatalf("💣 source: %v", err)
			}

			created, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: source, Reason: "remove"})
			if err != nil || len(created.Actions) != 1 {
				t.Fatalf("💣 request: %+v, %v", created, err)
			}

			actionID := strconv.FormatInt(created.Actions[0].ID, 10)
			service := &Service{}
			service.respond(notifications.NotificationResult{Response: notifications.NotificationResponse{ID: actionID, ActionIdentifier: decision}})

			result, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.View, ID: actionID})
			if err != nil || len(result.Actions) != 1 {
				t.Fatalf("💣 inspect decision: %+v, %v", result, err)
			}

			status := store.Denied
			if decision == store.ApproveDecision {
				status = store.Completed
			}

			if result.Actions[0].Status != status || result.Actions[0].Decision != decision {
				t.Errorf("✗ decision not performed: %+v", result.Actions[0])
			}

			_, sourceErr := os.Stat(source)
			if decision == store.ApproveDecision && !os.IsNotExist(sourceErr) || decision == store.DenyDecision && sourceErr != nil {
				t.Errorf("✗ decision file effect: %v", sourceErr)
			}

			if !t.Failed() {
				t.Log("✓ direct decision preserves the requested outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ notification actions perform decisions directly")
	}
}

// TestLinkedNotification verifies invariant #3: Linked decisions.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Approve and Deny on a move whose occupying delete is pending each return an
// activation that opens the GUI with the move's ID, the chosen decision, no
// diagnostic, and the question, which names the move, the delete, and the
// occupied path with the catalog's prompt. Both records and both files stay as
// they were.
func TestLinkedNotification(t *testing.T) {
	for _, decision := range []string{store.ApproveDecision, store.DenyDecision} {
		t.Run(decision, func(t *testing.T) {
			home := prepareHome(t)
			movedAction, deletedAction := recordLinkedPair(t, home)

			activation, hasActivation := decideNotification(movedAction.ID, decision)
			if !hasActivation || activation.ID != movedAction.ID || activation.Decision != decision || activation.Failure != "" {
				t.Errorf("✗ activation for a linked %s: %+v, %v", decision, activation, hasActivation)
			}

			promptKey := "prompt.blockedApprove"
			if decision == store.DenyDecision {
				promptKey = "prompt.blockedDeny"
			}

			linkedQuestion := activation.Result.Confirmation
			if linkedQuestion == nil || linkedQuestion.MoveID != movedAction.ID || linkedQuestion.BlockerID != deletedAction.ID || linkedQuestion.Path != deletedAction.Source || linkedQuestion.Prompt != appstrings.Text(promptKey) {
				t.Errorf("✗ question for a linked %s: %+v", decision, linkedQuestion)
			}

			for _, action := range []store.Action{movedAction, deletedAction} {
				viewResult, readErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(action.ID, 10)})
				if readErr != nil || len(viewResult.Actions) != 1 || !reflect.DeepEqual(viewResult.Actions[0], action) {
					t.Errorf("✗ action changed without consent: %+v, %v", viewResult, readErr)
				}
			}

			for path, contents := range map[string]string{movedAction.Source: "moving contents", deletedAction.Source: "occupying contents"} {
				fileContents, readErr := os.ReadFile(path)
				if readErr != nil || string(fileContents) != contents {
					t.Errorf("✗ file changed without consent: %q, %v", fileContents, readErr)
				}
			}

			if !t.Failed() {
				t.Log("✓ a linked decision is handed to the GUI unchanged")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ linked notification decisions open the GUI with their question")
	}
}

// TestNotificationOpening verifies invariant #4: Opening the GUI.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With no GUI executable beside the test program, Review, a click on the
// notification, and Approve on a move whose occupying delete is pending each
// leave both records pending and append the launch failure to the diagnostic
// log, after the line that the log already held.
func TestNotificationOpening(t *testing.T) {
	for _, identifier := range []string{"review", notifications.DefaultActionIdentifier, store.ApproveDecision} {
		t.Run(identifier, func(t *testing.T) {
			home := prepareHome(t)
			movedAction, deletedAction := recordLinkedPair(t, home)

			logPath := filepath.Join(home, ".saferm", "notifications.log")
			if err := os.WriteFile(logPath, []byte("previous diagnostic\n"), 0o600); err != nil {
				t.Fatalf("💣 diagnostic history: %v", err)
			}

			service := &Service{}
			service.respond(notifications.NotificationResult{Response: notifications.NotificationResponse{ID: strconv.FormatInt(movedAction.ID, 10), ActionIdentifier: identifier}})

			for _, action := range []store.Action{movedAction, deletedAction} {
				viewResult, readErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(action.ID, 10)})
				if readErr != nil || len(viewResult.Actions) != 1 || viewResult.Actions[0].Status != store.Pending {
					t.Errorf("✗ action decided by %q: %+v, %v", identifier, viewResult, readErr)
				}
			}

			diagnostics, readErr := os.ReadFile(logPath)
			if readErr != nil || !strings.HasPrefix(string(diagnostics), "previous diagnostic\n") || !strings.Contains(string(diagnostics), errs.ErrApplicationLaunch.Error()) {
				t.Errorf("✗ launch failure not logged: %q, %v", diagnostics, readErr)
			}

			if !t.Failed() {
				t.Log("✓ the response opens the GUI and decides nothing")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a GUI that cannot be opened is logged")
	}
}

// TestNotificationLaunch verifies invariant #5: Launch arguments.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// SafeRM Notify runs as a program in the installed layout, beside a GUI that
// records its command line, and answers one notification response. The
// activation that the recorded command line parses to is checked against the
// files and history:
//   - Review on a move whose occupying delete is pending: the move's ID alone, with both records pending
//   - Approve on that move: the move's ID, the decision, and a question that names both records, with both records pending and both files in place
//   - Approve on the occupying delete after the move's source was removed: the delete's ID, no decision, a diagnostic that reports the failed inspection, and a result with the delete completed and the move pending; the occupant's contents are in trash, and history holds the same two statuses
func TestNotificationLaunch(t *testing.T) {
	notifierPath := installPrograms(t)

	for _, launchCase := range []string{"review", "linked", "failed"} {
		t.Run(launchCase, func(t *testing.T) {
			home := prepareHome(t)
			movedAction, deletedAction := recordLinkedPair(t, home)

			respondedID, identifier := movedAction.ID, store.ApproveDecision

			switch launchCase {
			case "review":
				identifier = "review"
			case "failed":
				respondedID = deletedAction.ID

				if err := os.Remove(movedAction.Source); err != nil {
					t.Fatalf("💣 remove the move's source: %v", err)
				}
			}

			activation := answerNotification(t, notifierPath, respondedID, identifier)
			if activation.ID != respondedID {
				t.Fatalf("💣 the GUI was opened for action %d, want %d: %+v", activation.ID, respondedID, activation)
			}

			expectedStatuses := map[int64]int{movedAction.ID: store.Pending, deletedAction.ID: store.Pending}

			switch launchCase {
			case "review":
				if activation.Decision != "" || activation.Failure != "" || len(activation.Result.Actions) != 0 || activation.Result.Confirmation != nil {
					t.Errorf("✗ a review carried more than the ID: %+v", activation)
				}
			case "linked":
				question := activation.Result.Confirmation
				if activation.Decision != store.ApproveDecision || activation.Failure != "" || question == nil || question.MoveID != movedAction.ID || question.BlockerID != deletedAction.ID {
					t.Errorf("✗ a linked decision reached the GUI as %+v", activation)
				}

				for path, contents := range map[string]string{movedAction.Source: "moving contents", deletedAction.Source: "occupying contents"} {
					if fileContents, readErr := os.ReadFile(path); readErr != nil || string(fileContents) != contents {
						t.Errorf("✗ file changed before the answer: %q, %v", fileContents, readErr)
					}
				}
			case "failed":
				expectedStatuses[deletedAction.ID] = store.Completed

				resultStatuses := make(map[int64]int)
				for _, action := range activation.Result.Actions {
					resultStatuses[action.ID] = action.Status
				}

				if activation.Decision != "" || !strings.Contains(activation.Failure, errs.ErrFileInspect.Error()) || !reflect.DeepEqual(resultStatuses, expectedStatuses) {
					t.Errorf("✗ a failed decision reached the GUI as %+v", activation)
				}

				if trashedContents, readErr := os.ReadFile(filepath.Join(deletedAction.TrashPath, deletedAction.TrashID)); readErr != nil || string(trashedContents) != "occupying contents" {
					t.Errorf("✗ occupant is not in trash: %q, %v", trashedContents, readErr)
				}
			}

			for actionID, status := range expectedStatuses {
				viewResult, readErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(actionID, 10)})
				if readErr != nil || len(viewResult.Actions) != 1 || viewResult.Actions[0].Status != status {
					t.Errorf("✗ history for action %d, want status %d: %+v, %v", actionID, status, viewResult, readErr)
				}
			}

			if !t.Failed() {
				t.Log("✓ the GUI receives what the response produced")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ responses open the GUI with their ID, decision, diagnostic, and result")
	}
}

// TestMain runs the tests. A copy of this test program that was started under
// the name of an installed program plays that program instead, so that a test
// can run SafeRM Notify from the installed layout: under the GUI's name it
// records its command line, and under SafeRM Notify's name it answers one
// notification response.
func TestMain(m *testing.M) {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "saferm-app":
		recordLaunch()
	case "saferm-notify":
		respondOnce()
	default:
		os.Exit(m.Run())
	}
}

// recordLaunch writes this program's command line, as a JSON array, to the
// file that launchRecordVariable names. It writes the file under another name
// first, so that a reader never finds part of it.
func recordLaunch() {
	commandLine, err := json.Marshal(os.Args)
	if err == nil {
		recordPath := os.Getenv(launchRecordVariable)
		if err = os.WriteFile(recordPath+".partial", commandLine, 0o600); err == nil {
			err = os.Rename(recordPath+".partial", recordPath)
		}
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// respondOnce answers the notification response that the environment
// describes, as SafeRM Notify answers a response from the system.
func respondOnce() {
	(&Service{}).respond(notifications.NotificationResult{Response: notifications.NotificationResponse{
		ID: os.Getenv(responseIDVariable), ActionIdentifier: os.Getenv(responseActionVariable),
	}})
}

// installPrograms copies this test program to the places of the GUI and of
// SafeRM Notify in the installed layout, under a new temporary directory, and
// returns the path of the SafeRM Notify copy.
func installPrograms(t *testing.T) string {
	t.Helper()

	testProgram, err := os.Executable()
	if err != nil {
		t.Fatalf("💣 locate the test program: %v", err)
	}

	programContents, err := os.ReadFile(testProgram)
	if err != nil {
		t.Fatalf("💣 read the test program: %v", err)
	}

	guiDirectory := t.TempDir()
	notifierDirectory, extension := guiDirectory, ""

	switch runtime.GOOS {
	case "darwin":
		guiDirectory = filepath.Join(guiDirectory, "SafeRM.app", "Contents", "MacOS")
		notifierDirectory = filepath.Join(guiDirectory, "..", "Library", "LoginItems", "SafeRM Notify.app", "Contents", "MacOS")
	case "windows":
		extension = ".exe"
	}

	notifierPath := filepath.Join(notifierDirectory, "saferm-notify"+extension)

	for _, programPath := range []string{filepath.Join(guiDirectory, "saferm-app"+extension), notifierPath} {
		if err = os.MkdirAll(filepath.Dir(programPath), 0o700); err == nil {
			err = os.WriteFile(programPath, programContents, 0o700) //nolint:gosec // The copy is a program, so its owner must be able to run it.
		}

		if err != nil {
			t.Fatalf("💣 install %s: %v", programPath, err)
		}
	}

	return notifierPath
}

// answerNotification runs the installed SafeRM Notify copy once, with the
// response of the given action identifier to the notification of the given
// action, and returns the activation that the command line of the opened GUI
// parses to.
func answerNotification(t *testing.T, notifierPath string, actionID int64, identifier string) desktop.Activation {
	t.Helper()

	recordPath := filepath.Join(t.TempDir(), "command-line.json")

	notifier := exec.CommandContext(t.Context(), notifierPath)

	notifier.Env = append(os.Environ(), responseIDVariable+"="+strconv.FormatInt(actionID, 10), responseActionVariable+"="+identifier, launchRecordVariable+"="+recordPath)

	if output, err := notifier.CombinedOutput(); err != nil {
		t.Fatalf("💣 run SafeRM Notify: %v: %s", err, output)
	}

	var (
		recordedLine []byte
		readErr      error
	)

	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if recordedLine, readErr = os.ReadFile(recordPath); readErr == nil {
			break
		}
	}

	var commandLine []string
	if readErr != nil || json.Unmarshal(recordedLine, &commandLine) != nil {
		t.Fatalf("💣 the GUI was not opened: %q, %v", recordedLine, readErr)
	}

	return desktop.ParseActivation(commandLine)
}

// prepareHome points the home directory at a new temporary directory and
// returns it.
func prepareHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	return home
}

// recordLinkedPair records a move that waits for the pending delete of its
// protected occupant, and returns the move and the delete.
func recordLinkedPair(t *testing.T, home string) (moved, deleted store.Action) {
	t.Helper()

	source := filepath.Join(home, "source")

	destination := filepath.Join(home, ".occupant")
	for path, contents := range map[string]string{source: "moving contents", destination: "occupying contents"} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatalf("💣 create files: %v", err)
		}
	}

	writeReviewRules(t, home, destination)

	pairResult, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Move, Source: source, Destination: destination, Reason: "replace", Force: true})
	if err != nil || len(pairResult.Actions) != 2 {
		t.Fatalf("💣 prepare linked requests: %+v, %v", pairResult, err)
	}

	return pairResult.Actions[0], pairResult.Actions[1]
}

// writeReviewRules writes a configuration with a test trash directory and the
// review patterns.
func writeReviewRules(t *testing.T, home string, patterns ...string) {
	t.Helper()

	configDirectory := filepath.Join(home, ".saferm")
	if err := os.MkdirAll(configDirectory, 0o700); err != nil {
		t.Fatalf("💣 settings directory: %v", err)
	}

	quotedPatterns := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		quotedPatterns = append(quotedPatterns, strconv.Quote(pattern))
	}

	settings := fmt.Sprintf("trash-path = %q\nrequire-review = [%s]\n", filepath.Join(home, "trash"), strings.Join(quotedPatterns, ", "))
	if err := os.WriteFile(filepath.Join(configDirectory, "config.toml"), []byte(settings), 0o600); err != nil {
		t.Fatalf("💣 settings: %v", err)
	}
}
