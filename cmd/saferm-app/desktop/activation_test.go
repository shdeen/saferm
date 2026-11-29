package desktop

// Invariants tested:
//  1. Launch arguments: The arguments that open the GUI for an activation are read back as the same activation.
//  2. Other command lines: A command line that names no valid activation gives the GUI nothing to show.
//  3. Missing GUI: Opening the GUI fails with its own error when the activation names no action or the GUI executable is absent.

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// TestLaunchArguments verifies invariant #1: Launch arguments.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// For a plain review, for a decision with its question, and for a failure with
// its partial result, the arguments built for the activation follow the
// program name and are read back as an activation with the same ID, decision,
// diagnostic, and result. The diagnostic holds quotation marks, a line break,
// and text that looks like an option.
func TestLaunchArguments(t *testing.T) {
	requestTime := time.Date(2026, 11, 27, 13, 2, 0, 0, time.UTC)
	movedAction := store.Action{ID: 7, Type: store.MoveType, Status: store.Pending, Source: "/home/me/a b", Destination: "/home/me/c", Reason: "replace", CreatedAt: requestTime, UpdatedAt: requestTime, BlockerID: 8}
	deletedAction := store.Action{ID: 8, Type: store.DeleteType, Status: store.Completed, Source: "/home/me/c", TrashID: "item", TrashPath: "/home/me/trash", Reason: "replace", CreatedAt: requestTime, UpdatedAt: requestTime, ResolvedAt: requestTime}

	for name, activation := range map[string]Activation{
		"review":   {ID: 42},
		"decision": {ID: 7, Decision: store.ApproveDecision, Result: saferm.Result{Actions: []store.Action{movedAction, deletedAction}, Confirmation: &saferm.Confirmation{Prompt: "Move #{{.MoveID}}?", Path: "/home/me/c", MoveID: 7, BlockerID: 8}}},
		"failure":  {ID: 7, Failure: "7 \"/home/me/a b\": changed\n--review 3 -x", Result: saferm.Result{Actions: []store.Action{deletedAction, movedAction}, Problems: []string{"a \"quoted\" problem"}}},
	} {
		t.Run(name, func(t *testing.T) {
			arguments, err := activation.formatArguments()
			if err != nil {
				t.Fatalf("💣 no arguments to read back: %v", err)
			}

			readBack := ParseActivation(append([]string{"saferm-app"}, arguments...))

			expectedJSON, expectedErr := json.Marshal(activation)

			readBackJSON, readBackErr := json.Marshal(readBack)
			if expectedErr != nil || readBackErr != nil {
				t.Fatalf("💣 activations cannot be compared: %v, %v", expectedErr, readBackErr)
			}

			if string(readBackJSON) != string(expectedJSON) {
				t.Errorf("✗ read back %s, want %s", readBackJSON, expectedJSON)
			}

			if !t.Failed() {
				t.Log("✓ the activation survives its launch arguments")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ launch arguments carry every kind of activation")
	}
}

// TestOtherCommandLines verifies invariant #2: Other command lines.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Each of these command lines is read as the empty activation: no arguments at
// all, the program name alone, --review without an ID, an ID that is zero,
// negative, or no number, a surplus argument, an unknown option, a decision
// that is neither approve nor deny, a decision together with a failure, and a
// result that is no JSON document.
func TestOtherCommandLines(t *testing.T) {
	for _, commandLine := range [][]string{
		nil,
		{"saferm-app"},
		{"saferm-app", "--review"},
		{"saferm-app", "--review", "0"},
		{"saferm-app", "--review=-4"},
		{"saferm-app", "--review", "seven"},
		{"saferm-app", "--review", "5", "surplus"},
		{"saferm-app", "--unknown"},
		{"saferm-app", "--review", "5", "--decision", "maybe"},
		{"saferm-app", "--review", "5", "--decision", "approve", "--failure", "changed"},
		{"saferm-app", "--review", "5", "--failure", "changed", "--result", "{"},
	} {
		if activation := ParseActivation(commandLine); activation.ID != 0 || activation.Decision != "" || activation.Failure != "" || activation.Result.Actions != nil {
			t.Errorf("✗ %q is read as %+v", commandLine, activation)
		}
	}

	if !t.Failed() {
		t.Log("✓ other command lines name nothing to show")
	}
}

// TestMissingGUI verifies invariant #3: Missing GUI.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Opening the GUI for an activation whose ID is zero returns the invalid-input
// error. With no GUI executable where the test program would have one, opening
// the GUI for action 7 returns the application-launch error.
func TestMissingGUI(t *testing.T) {
	if err := Open(&Activation{}); !errors.Is(err, errs.ErrInputInvalid) {
		t.Errorf("✗ activation without an ID: %v", err)
	}

	if err := Open(&Activation{ID: 7}); !errors.Is(err, errs.ErrApplicationLaunch) {
		t.Errorf("✗ missing GUI executable: %v", err)
	}

	if !t.Failed() {
		t.Log("✓ a GUI that cannot be opened is reported")
	}
}
