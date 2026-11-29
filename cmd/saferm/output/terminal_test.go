package output

// Invariants tested:
//  1. JSON configuration: Default configuration is valid JSON even when active TOML is malformed.
//  2. Reset consent: Configuration resets only after affirmative terminal input, and a declined reset is reported as unfinished.
//  3. Restore review output: A pending occupying delete is rendered alongside the identifiable restore error.
//  4. Unfinished commands: A command whose own request was saved pending, or whose question was declined or left unanswered, writes its result and is reported as unfinished without a further diagnostic; every command that did what it was asked is reported as finished.
//  5. Confirmation input: Submitted defaults apply; refusal and EOF preserve the existing item.
//  6. List selection: A list counts every action that matches both filters. Its text holds the most recent matches by ID, up to the limit, with the count of the matches when it leaves some out. Its JSON holds every match, oldest first, unless a positive limit selects the most recent ones, newest first.
//  7. List order: The text of a list holds pending matches first and then the most recent of the other matches, each group oldest first, and never more matches than its limit. Pending matches fill the limit first: when they alone exceed it, the list holds the most recent of them and no other match. When the list leaves matches out, the count of the matches follows the last action directly.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// TestDefaultJSON verifies invariant #1: JSON configuration.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// The default configuration renders as valid structured JSON and contains the
// values decoded from the embedded source without reading malformed active TOML.
func TestDefaultJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	configPath := filepath.Join(home, config.Directory, config.Filename)
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatalf("💣 fixture directory: %v", err)
	}

	if err := os.WriteFile(configPath, []byte("invalid = ["), 0o600); err != nil {
		t.Fatalf("💣 fixture file: %v", err)
	}

	var buffer bytes.Buffer

	terminal := Terminal{Input: strings.NewReader(""), Output: &buffer, Errors: &bytes.Buffer{}, JSON: true}

	err := terminal.Execute(t.Context(), &saferm.Request{Command: saferm.Config, Default: true})
	if err != nil || !json.Valid(buffer.Bytes()) {
		t.Errorf("✗ default JSON: %v, %q", err, buffer.String())
	}

	var settings config.Settings
	if err = json.Unmarshal(buffer.Bytes(), &settings); err != nil {
		t.Errorf("✗ decoding JSON: %v", err)
	}

	defaults, err := config.Decode(config.DefaultDocument)
	if err != nil {
		t.Fatalf("💣 embedded config: %v", err)
	}

	if settings.TrashPath == nil || defaults.TrashPath == nil {
		t.Error("✗ default path missing")
	} else if *settings.TrashPath != *defaults.TrashPath {
		t.Error("✗ default path altered")
	}

	if !t.Failed() {
		t.Log("✓ independent default JSON")
	}
}

// TestResetConsent verifies invariant #2: Reset consent.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Reset replaces the file after an affirmative response or submitted default
// and returns no error. Refusal and EOF preserve its bytes, write the
// cancellation notice to the output, and return the unfinished-command error.
// JSON prompts and results remain valid JSON.
func TestResetConsent(t *testing.T) {
	for _, testCase := range []struct {
		input         string
		approve, json bool
	}{
		{"n\n", false, false},
		{"", false, false},
		{"\n", true, false},
		{"y\n", true, true},
		{"n\n", false, true},
	} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)

		configPath := filepath.Join(home, config.Directory, config.Filename)
		if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
			t.Fatalf("💣 fixture directory: %v", err)
		}

		original := "retain-period = 7\n"
		if err := os.WriteFile(configPath, []byte(original), 0o600); err != nil {
			t.Fatalf("💣 fixture config: %v", err)
		}

		var output, prompts bytes.Buffer

		terminal := Terminal{Input: strings.NewReader(testCase.input), Output: &output, Errors: &prompts, JSON: testCase.json}

		request := saferm.Request{Command: saferm.Config, Setup: true, Reset: true}
		if err := terminal.Execute(t.Context(), &request); testCase.approve && err != nil || !testCase.approve && (!errors.Is(err, errs.ErrCommandUnfinished) || !strings.Contains(output.String(), appstrings.Text("notice.canceled"))) {
			t.Errorf("✗ reset: %v, %q", err, output.String())
		}

		if request.Confirmed {
			t.Error("✗ terminal confirmation changed the caller's request")
		}

		document, err := os.ReadFile(configPath)
		if err != nil {
			t.Errorf("✗ config disappeared: %v", err)
		}

		if testCase.approve {
			if string(document) != config.DefaultDocument {
				t.Error("✗ approved reset omitted defaults")
			}
		} else if string(document) != original {
			t.Error("✗ declined reset changed config")
		}

		if testCase.json && (!json.Valid(output.Bytes()) || !json.Valid(prompts.Bytes())) {
			t.Error("✗ JSON interaction emitted invalid JSON")
		}
	}

	if !t.Failed() {
		t.Log("✓ configuration replacement requires consent")
	}
}

// TestRestorePendingOutput verifies invariant #3: Restore review output.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Text and JSON both expose the pending occupant delete while returning the
// restore error. Force omits confirmation without bypassing the review rule.
func TestRestorePendingOutput(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		t.Run("json="+strconv.FormatBool(asJSON), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			source := filepath.Join(home, "source")
			if err := os.WriteFile(source, []byte("original"), 0o600); err != nil {
				t.Fatalf("💣 original file: %v", err)
			}

			if _, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Config, Setup: true}); err != nil {
				t.Fatalf("💣 configuration: %v", err)
			}

			original, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: source, Reason: "retain original"})
			if err != nil || len(original.Actions) != 1 {
				t.Fatalf("💣 original delete: %+v, %v", original, err)
			}

			if err := os.WriteFile(source, []byte("occupant"), 0o600); err != nil {
				t.Fatalf("💣 occupant file: %v", err)
			}

			settings := fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", original.Actions[0].TrashPath, source)
			if err := os.WriteFile(filepath.Join(home, config.Directory, config.Filename), []byte(settings), 0o600); err != nil {
				t.Fatalf("💣 review configuration: %v", err)
			}

			var results, diagnostics bytes.Buffer

			terminal := Terminal{Input: strings.NewReader(""), Output: &results, Errors: &diagnostics, JSON: asJSON}

			err = terminal.Execute(t.Context(), &saferm.Request{Command: saferm.Restore, ID: strconv.FormatInt(original.Actions[0].ID, 10), Force: true})
			if !errors.Is(err, errs.ErrRestorePending) || diagnostics.Len() != 0 {
				t.Errorf("✗ force prompted or bypassed review: %v, %q", err, diagnostics.String())
			}

			if err == nil {
				return
			}

			if writeErr := terminal.Failure(err); writeErr != nil || !strings.Contains(diagnostics.String(), errs.ErrRestorePending.Error()) {
				t.Errorf("✗ restore error output: %q, %v", diagnostics.String(), writeErr)
			}

			if asJSON {
				var printedResult saferm.Result
				if decodeErr := json.Unmarshal(results.Bytes(), &printedResult); decodeErr != nil || len(printedResult.Actions) != 1 {
					t.Fatalf("💣 no single action in the restore JSON to inspect: %q, %v", results.String(), decodeErr)
				}

				if pending := printedResult.Actions[0]; pending.Type != saferm.Delete || pending.Status != store.Pending || pending.ID == original.Actions[0].ID {
					t.Errorf("✗ pending delete JSON: %+v", pending)
				}
			} else if !strings.Contains(results.String(), appstrings.Text("status.2")) || strings.Contains(results.String(), appstrings.Text("status.4")) {
				t.Errorf("✗ pending restore text claims wrong outcome: %q", results.String())
			}

			if !t.Failed() {
				t.Log("✓ restore case preserves its required outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ pending delete is rendered with the restore error")
	}
}

// TestUnfinishedCommands verifies invariant #4: Unfinished commands.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// In text and in JSON: a delete of a protected file returns the unfinished
// error, writes the pending action with its ID to the output, and writes
// nothing to the error stream. A move to an occupied path whose question is
// answered no, answered with an empty line, or left unanswered returns the
// unfinished error, writes the question to the error stream and the
// cancellation notice to the output, and leaves both files and history as
// they were; answered yes, it returns no error and replaces the occupant.
// Viewing the pending action, listing it, denying it, deleting an unprotected
// file, and a setup request for a configuration that exists each return no
// error and write their result.
func TestUnfinishedCommands(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		t.Run("json="+strconv.FormatBool(asJSON), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			protected, plain, moving, occupied := filepath.Join(home, "protected"), filepath.Join(home, "plain"), filepath.Join(home, "moving"), filepath.Join(home, "occupied")
			for path, contents := range map[string]string{protected: "protected", plain: "plain", moving: "moving", occupied: "occupying"} {
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatalf("💣 fixture file: %v", err)
				}
			}

			if err := os.Mkdir(filepath.Join(home, config.Directory), 0o700); err != nil {
				t.Fatalf("💣 fixture directory: %v", err)
			}

			settings := fmt.Sprintf("trash-path = %q\nrequire-review = [%q]\n", filepath.Join(home, "trash"), protected)
			if err := os.WriteFile(filepath.Join(home, config.Directory, config.Filename), []byte(settings), 0o600); err != nil {
				t.Fatalf("💣 review configuration: %v", err)
			}

			var results, diagnostics bytes.Buffer

			terminal := Terminal{Input: strings.NewReader(""), Output: &results, Errors: &diagnostics, JSON: asJSON}
			if err := terminal.Execute(t.Context(), &saferm.Request{Command: saferm.Delete, Source: protected, Reason: "remove"}); !errors.Is(err, errs.ErrCommandUnfinished) || diagnostics.Len() != 0 {
				t.Errorf("✗ pending delete: %v, %q", err, diagnostics.String())
			}

			history, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
			if err != nil || len(history.Actions) != 1 || history.Actions[0].Status != store.Pending {
				t.Fatalf("💣 pending action was not saved: %+v, %v", history, err)
			}

			pendingID := strconv.FormatInt(history.Actions[0].ID, 10)

			if asJSON {
				var printedResult saferm.Result
				if decodeErr := json.Unmarshal(results.Bytes(), &printedResult); decodeErr != nil || len(printedResult.Actions) != 1 || printedResult.Actions[0].ID != history.Actions[0].ID || printedResult.Actions[0].Status != store.Pending || printedResult.Actions[0].Source != history.Actions[0].Source {
					t.Errorf("✗ pending result JSON lacks its action: %q, %v", results.String(), decodeErr)
				}
			} else if !slices.Contains(strings.Fields(strings.ReplaceAll(results.String(), ":", " ")), pendingID) || !strings.Contains(results.String(), history.Actions[0].Source) {
				t.Errorf("✗ pending result text lacks its action: %q", results.String())
			}

			moveRequest := saferm.Request{Command: saferm.Move, Source: moving, Destination: occupied, Reason: "replace"}

			for _, answer := range []string{"n\n", "\n", ""} {
				results.Reset()
				diagnostics.Reset()

				terminal.Input = strings.NewReader(answer)
				if err := terminal.Execute(t.Context(), &moveRequest); !errors.Is(err, errs.ErrCommandUnfinished) || !strings.Contains(results.String(), appstrings.Text("notice.canceled")) || !strings.Contains(diagnostics.String(), appstrings.Text("prompt.defaultNoHint")) {
					t.Errorf("✗ answer %q: %v, %q, %q", answer, err, results.String(), diagnostics.String())
				}

				unchanged, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
				if err != nil || len(unchanged.Actions) != 1 {
					t.Errorf("✗ a declined question changed history: %+v, %v", unchanged, err)
				}

				for path, contents := range map[string]string{moving: "moving", occupied: "occupying"} {
					if kept, err := os.ReadFile(path); err != nil || string(kept) != contents {
						t.Errorf("✗ a declined question changed %q: %q, %v", path, kept, err)
					}
				}
			}

			for _, finished := range []struct {
				request saferm.Request
				answer  string
			}{
				{moveRequest, "y\n"},
				{saferm.Request{Command: saferm.View, ID: pendingID}, ""},
				{saferm.Request{Command: saferm.List, Status: appstrings.Text("status.2")}, ""},
				{saferm.Request{Command: saferm.Dispose, ID: pendingID, Decision: store.DenyDecision}, ""},
				{saferm.Request{Command: saferm.Delete, Source: plain, Reason: "remove"}, ""},
				{saferm.Request{Command: saferm.Config, Setup: true}, ""},
			} {
				results.Reset()

				terminal.Input = strings.NewReader(finished.answer)
				if err := terminal.Execute(t.Context(), &finished.request); err != nil || results.Len() == 0 {
					t.Errorf("✗ finished %s: %v, %q", finished.request.Command, err, results.String())
				}
			}

			if replaced, err := os.ReadFile(occupied); err != nil || string(replaced) != "moving" {
				t.Errorf("✗ confirmed replacement: %q, %v", replaced, err)
			}

			if !t.Failed() {
				t.Log("✓ unfinished and finished commands are told apart")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a command reports whether it did what it was asked")
	}
}

// TestConfirmation verifies invariant #5: Confirmation input.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A newline accepts a yes default, y and yes accept, n declines, EOF declines,
// and a no default declines an empty submission. The prompt includes the catalog
// question and the terminal hint for the actual default.
func TestConfirmation(t *testing.T) {
	for _, testCase := range []struct {
		input                string
		defaultYes, approved bool
	}{
		{"\n", true, true}, {"y\n", false, true}, {"YES\n", false, true}, {"n\n", true, false}, {"", true, false}, {"y", true, false}, {"\n", false, false},
	} {
		var buffer bytes.Buffer

		terminal := Terminal{Input: strings.NewReader(testCase.input), Output: &buffer, Errors: &buffer}
		prompt := appstrings.Text("prompt.configReset")

		approved, err := terminal.confirm(t.Context(), saferm.Confirmation{Prompt: prompt, DefaultYes: testCase.defaultYes})
		if err != nil || approved != testCase.approved {
			t.Errorf("✗ response %q default %v: %v, %v", testCase.input, testCase.defaultYes, approved, err)
		}

		hintKey := "prompt.defaultNoHint"
		if testCase.defaultYes {
			hintKey = "prompt.defaultYesHint"
		}

		if buffer.String() != prompt+" "+appstrings.Text(hintKey)+"\n" {
			t.Error("✗ configured question or default answer hint missing")
		}
	}

	if !t.Failed() {
		t.Log("✓ confirmation semantics")
	}
}

// TestListSelection verifies invariant #6: List selection.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// History holds 47 deletes interleaved with moves, the newest record being a
// move, and each list asks for completed deletes. The text list holds the
// names of the newest deletes by ID and of no other delete: twenty with a
// limit of twenty, three with a limit of three, and all 47 with no limit,
// with a limit of 47, of 48, and of the largest integer. A text list that
// leaves deletes out ends with the catalog count of the deletes shown and of
// the 47 that match, and a text list of all 47 holds no such count. The JSON
// list holds all 47, oldest first, with no limit, and the newest deletes,
// newest first, with a positive limit: five with a limit of five, and all 47
// with a limit of 48. No list holds a move. A list whose two filters match
// nothing is text that names no file, and an empty array as JSON.
func TestListSelection(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settings := fmt.Sprintf("trash-path = %q\n", filepath.Join(home, "trash"))
	if err = errors.Join(os.Mkdir(filepath.Join(home, config.Directory), 0o700), os.WriteFile(filepath.Join(home, config.Directory, config.Filename), []byte(settings), 0o600)); err != nil {
		t.Fatalf("💣 fixture configuration: %v", err)
	}

	deleteIDs, deleteNames := make([]int64, 0, 47), make([]string, 0, 47)

	for index := range 47 {
		deleteNames = append(deleteNames, fmt.Sprintf("deleted %02d", index))

		deleted, moved := filepath.Join(home, deleteNames[index]), filepath.Join(home, fmt.Sprintf("moving %02d", index))
		if err = errors.Join(os.WriteFile(deleted, []byte("deleted contents"), 0o600), os.WriteFile(moved, []byte("moving contents"), 0o600)); err != nil {
			t.Fatalf("💣 fixture files: %v", err)
		}

		recorded, deleteErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: deleted, Reason: "remove"})
		if _, moveErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Move, Source: moved, Destination: moved + " moved", Reason: "relocate"}); deleteErr != nil || moveErr != nil || len(recorded.Actions) != 1 {
			t.Fatalf("💣 fixture actions: %+v, %v, %v", recorded, deleteErr, moveErr)
		}

		deleteIDs = append(deleteIDs, recorded.Actions[0].ID)
	}

	newestFirst := make([]int64, 0, len(deleteIDs))
	for _, deleteID := range slices.Backward(deleteIDs) {
		newestFirst = append(newestFirst, deleteID)
	}

	deletes := saferm.Request{Command: saferm.List, Type: saferm.Delete, Status: appstrings.Text("status.1")}

	for _, testCase := range []struct {
		name      string
		asJSON    bool
		limit     int
		listedIDs []int64
	}{
		{"text, limit of twenty", false, 20, newestFirst[:20]},
		{"text, limit of three", false, 3, newestFirst[:3]},
		{"text, no limit", false, 0, newestFirst},
		{"text, limit equal to matches", false, 47, newestFirst},
		{"text, limit beyond matches", false, 48, newestFirst},
		{"text, largest limit", false, math.MaxInt, newestFirst},
		{"JSON, no limit", true, 0, deleteIDs},
		{"JSON, limit of five", true, 5, newestFirst[:5]},
		{"JSON, limit beyond matches", true, 48, newestFirst},
	} {
		var listed bytes.Buffer
		if err := (Terminal{Output: &listed, JSON: testCase.asJSON}).ListActions(t.Context(), &deletes, testCase.limit); err != nil {
			t.Errorf("✗ %s: %v", testCase.name, err)
		}

		listedIDs, wantIDs := make([]int64, 0, len(testCase.listedIDs)), testCase.listedIDs

		if testCase.asJSON {
			var listedActions []store.Action
			if err := json.Unmarshal(listed.Bytes(), &listedActions); err != nil {
				t.Errorf("✗ %s: JSON: %v", testCase.name, err)
			}

			for actionIndex := range listedActions {
				listedIDs = append(listedIDs, listedActions[actionIndex].ID)
			}
		} else {
			wantIDs = slices.Sorted(slices.Values(wantIDs))

			for deleteIndex, deleteName := range deleteNames {
				if strings.Contains(listed.String(), deleteName) {
					listedIDs = append(listedIDs, deleteIDs[deleteIndex])
				}
			}

			if strings.Contains(listed.String(), "moving") {
				t.Errorf("✗ %s: the list holds a move: %q", testCase.name, listed.String())
			}

			omittedText := fmt.Sprintf(appstrings.Text("list.omitted"), len(testCase.listedIDs), len(deleteIDs))
			if hasCount := strings.HasSuffix(listed.String(), "\n"+omittedText+"\n"); hasCount != (len(testCase.listedIDs) < len(deleteIDs)) {
				t.Errorf("✗ %s: count of omitted actions: %q", testCase.name, listed.String())
			}
		}

		if !slices.Equal(listedIDs, wantIDs) {
			t.Errorf("✗ %s: listed IDs: got %v, want %v", testCase.name, listedIDs, wantIDs)
		}
	}

	unmatched := saferm.Request{Command: saferm.List, Type: saferm.Move, Status: appstrings.Text("status.3")}

	var emptyText, emptyJSON bytes.Buffer
	if err := (Terminal{Output: &emptyText}).ListActions(t.Context(), &unmatched, 3); err != nil || emptyText.Len() == 0 || strings.Contains(emptyText.String(), "moving") {
		t.Errorf("✗ text of a list without matches: %q, %v", emptyText.String(), err)
	}

	if err := (Terminal{Output: &emptyJSON, JSON: true}).ListActions(t.Context(), &unmatched, 3); err != nil || strings.TrimSpace(emptyJSON.String()) != "[]" {
		t.Errorf("✗ JSON of a list without matches: %q, %v", emptyJSON.String(), err)
	}

	if !t.Failed() {
		t.Log("✓ a list counts every match and selects the most recent ones")
	}
}

// TestListOrder verifies invariant #7: List order.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// History holds eight deletes, of which the third and the sixth are pending.
// The text list holds one line for each action that it shows, in this order:
// the two pending deletes, older first, then the most recent of the six
// completed deletes, oldest first. With no limit, with a limit of eight, and
// with a limit of twenty it shows all eight and no count. With a limit of
// five it shows the two pending deletes and the three newest completed ones,
// and with a limit of three the two pending deletes and the newest completed
// one. With a limit of two it shows the two pending deletes and no other, and
// with a limit of one only the newer pending delete. A list of completed
// deletes with a limit of two shows the two newest, older first, and a list
// of pending deletes with a limit of one shows the newer of them. A list that
// leaves deletes out ends with the catalog count
// of the deletes shown and of the deletes that match, directly after its last
// action, and a list of every match holds no such count.
func TestListOrder(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settings := fmt.Sprintf("trash-path = %q\nrequire-review = [\"held-*\"]\n", filepath.Join(home, "trash"))
	if err = errors.Join(os.Mkdir(filepath.Join(home, config.Directory), 0o700), os.WriteFile(filepath.Join(home, config.Directory, config.Filename), []byte(settings), 0o600)); err != nil {
		t.Fatalf("💣 fixture configuration: %v", err)
	}

	var pendingIDs, completedIDs []int64

	for _, name := range []string{"plain-0", "plain-1", "held-0", "plain-2", "plain-3", "held-1", "plain-4", "plain-5"} {
		source := filepath.Join(home, name)
		if err = os.WriteFile(source, []byte("contents"), 0o600); err != nil {
			t.Fatalf("💣 fixture file: %v", err)
		}

		recorded, deleteErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: source, Reason: "remove"})
		if deleteErr != nil || len(recorded.Actions) != 1 {
			t.Fatalf("💣 fixture action: %+v, %v", recorded, deleteErr)
		}

		if recorded.Actions[0].Status == store.Pending {
			pendingIDs = append(pendingIDs, recorded.Actions[0].ID)
		} else {
			completedIDs = append(completedIDs, recorded.Actions[0].ID)
		}
	}

	if len(pendingIDs) != 2 || len(completedIDs) != 6 {
		t.Fatalf("💣 fixture statuses: pending %v, completed %v", pendingIDs, completedIDs)
	}

	everyDelete := saferm.Request{Command: saferm.List}
	completedDeletes := saferm.Request{Command: saferm.List, Status: appstrings.Text("status.1")}
	pendingDeletes := saferm.Request{Command: saferm.List, Status: appstrings.Text("status.2")}

	for _, testCase := range []struct {
		name       string
		request    *saferm.Request
		limit      int
		listedIDs  []int64
		matchCount int
	}{
		{"no limit", &everyDelete, 0, slices.Concat(pendingIDs, completedIDs), 8},
		{"limit equal to matches", &everyDelete, 8, slices.Concat(pendingIDs, completedIDs), 8},
		{"limit beyond matches", &everyDelete, 20, slices.Concat(pendingIDs, completedIDs), 8},
		{"limit of five", &everyDelete, 5, slices.Concat(pendingIDs, completedIDs[3:]), 8},
		{"limit of three", &everyDelete, 3, slices.Concat(pendingIDs, completedIDs[5:]), 8},
		{"limit equal to the pending", &everyDelete, 2, pendingIDs, 8},
		{"limit below the pending", &everyDelete, 1, pendingIDs[1:], 8},
		{"completed, limit of two", &completedDeletes, 2, completedIDs[4:], 6},
		{"pending, limit of one", &pendingDeletes, 1, pendingIDs[1:], 2},
	} {
		var listed bytes.Buffer
		if err := (Terminal{Output: &listed}).ListActions(t.Context(), testCase.request, testCase.limit); err != nil {
			t.Errorf("✗ %s: %v", testCase.name, err)
		}

		rowsText, hasCount := strings.CutSuffix(listed.String(), fmt.Sprintf(appstrings.Text("list.omitted"), len(testCase.listedIDs), testCase.matchCount)+"\n")
		if hasCount != (len(testCase.listedIDs) < testCase.matchCount) {
			t.Errorf("✗ %s: count of omitted actions: %q", testCase.name, listed.String())
		}

		listedIDs := make([]string, 0, len(testCase.listedIDs))
		for _, rowCells := range listRows(t, rowsText) {
			listedIDs = append(listedIDs, rowCells[0])
		}

		wantIDs := make([]string, 0, len(testCase.listedIDs))
		for _, listedID := range testCase.listedIDs {
			wantIDs = append(wantIDs, strconv.FormatInt(listedID, 10))
		}

		if !slices.Equal(listedIDs, wantIDs) {
			t.Errorf("✗ %s: listed IDs: got %v, want %v", testCase.name, listedIDs, wantIDs)
		}
	}

	if !t.Failed() {
		t.Log("✓ a text list shows pending actions first and then the most recent, oldest first")
	}
}
