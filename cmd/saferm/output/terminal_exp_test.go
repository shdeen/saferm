package output

// Invariants tested:
//  1. Output failures: A result or a diagnostic that cannot be written returns the output error, and a command whose result could not be written is never reported as merely unfinished.
//  2. Interrupted questions: An interrupt while a question waits for its answer ends the command with the cancellation error and changes neither files nor history.
//  3. Changed targets: An answer of yes replaces only the unchanged item that the question was about; when another item, a changed item, or no item is at the target, the command fails, the moving file stays, and whatever is at the target stays. The question written as JSON holds no observation of the item.
//  4. Refused lists: A list whose status filter names no status returns the invalid-input error and writes nothing, as text and as JSON.
//  5. Confirmation parsing: Only a complete affirmative line or a submitted affirmative default gives consent, and paths remain literal.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// TestOutputFailures verifies invariant #1: Output failures.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// When the output stream rejects a write, a pending delete, declined move, or
// completed delete returns ErrOutputWrite without ErrCommandUnfinished. History
// retains the pending and completed deletes. Writing the version or a text or JSON
// failure to a refusing stream also returns ErrOutputWrite.
func TestOutputFailures(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	protected, plain, moving, occupied := filepath.Join(home, "protected"), filepath.Join(home, "plain"), filepath.Join(home, "moving"), filepath.Join(home, "occupied")
	for _, path := range []string{protected, plain, moving, occupied} {
		if err := os.WriteFile(path, []byte("contents"), 0o600); err != nil {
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

	refusedOutput := refusingWriter{test: t}

	for _, request := range []saferm.Request{
		{Command: saferm.Delete, Source: protected, Reason: "remove"},
		{Command: saferm.Move, Source: moving, Destination: occupied, Reason: "replace"},
		{Command: saferm.Delete, Source: plain, Reason: "remove"},
	} {
		terminal := Terminal{Input: strings.NewReader("n\n"), Output: refusedOutput, Errors: &bytes.Buffer{}}
		if err := terminal.Execute(t.Context(), &request); !errors.Is(err, errs.ErrOutputWrite) || errors.Is(err, errs.ErrCommandUnfinished) {
			t.Errorf("✗ %s with a refused output: %v", request.Command, err)
		}
	}

	history, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
	if err != nil || len(history.Actions) != 2 || history.Actions[0].Status != store.Pending || history.Actions[1].Status != store.Completed {
		t.Errorf("✗ recorded actions after refused output: %+v, %v", history.Actions, err)
	}

	if err := (Terminal{Output: refusedOutput}).Version("saferm", "1.2.3"); !errors.Is(err, errs.ErrOutputWrite) {
		t.Errorf("✗ version with a refused output: %v", err)
	}

	for _, asJSON := range []bool{false, true} {
		if err := (Terminal{Errors: refusedOutput, JSON: asJSON}).Failure(errs.ErrInputMissing); !errors.Is(err, errs.ErrOutputWrite) {
			t.Errorf("✗ failure with a refused error stream: %v", err)
		}
	}

	if !t.Failed() {
		t.Log("✓ refused output is reported as an output error")
	}
}

// TestInterruptedQuestion verifies invariant #2: Interrupted questions.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A move to an occupied path writes its question, and the command's context
// is canceled while no answer has arrived. The command returns the
// cancellation error and not the unfinished-command error, writes no result,
// records no action, and leaves both files as they were.
func TestInterruptedQuestion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	moving, occupied := filepath.Join(home, "moving"), filepath.Join(home, "occupied")
	for path, contents := range map[string]string{moving: "moving", occupied: "occupying"} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatalf("💣 fixture file: %v", err)
		}
	}

	unansweredInput, inputEnd := io.Pipe()

	t.Cleanup(func() {
		if err := inputEnd.Close(); err != nil {
			t.Errorf("✗ close unanswered input: %v", err)
		}
	})

	interruptible, interrupt := context.WithCancel(t.Context())
	defer interrupt()

	var results bytes.Buffer

	terminal := Terminal{Input: unansweredInput, Output: &results, Errors: interruptingWriter{test: t, interrupt: interrupt}}

	err := terminal.Execute(interruptible, &saferm.Request{Command: saferm.Move, Source: moving, Destination: occupied, Reason: "replace"})
	if !errors.Is(err, errs.ErrOperationCanceled) || errors.Is(err, errs.ErrCommandUnfinished) || results.Len() != 0 {
		t.Errorf("✗ interrupted question: %v, %q", err, results.String())
	}

	history, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
	if err != nil || len(history.Actions) != 0 {
		t.Errorf("✗ an interrupted question changed history: %+v, %v", history.Actions, err)
	}

	for path, contents := range map[string]string{moving: "moving", occupied: "occupying"} {
		if kept, err := os.ReadFile(path); err != nil || string(kept) != contents {
			t.Errorf("✗ an interrupted question changed %q: %q, %v", path, kept, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ an interrupted question cancels the command without changes")
	}
}

// TestChangedTarget verifies invariant #3: Changed targets.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// If a different file, a populated directory, an empty directory, or nothing replaces
// the original occupant while the prompt is open, yes returns ErrFileChanged with the
// affected path. A replacement file can even have the same size and modification
// time. The request produces no result or history record, returns no
// ErrCommandUnfinished, and preserves the moving file and the new target state. In
// JSON the question contains only the prompt, original path, and false default.
func TestChangedTarget(t *testing.T) {
	for _, replacement := range []string{"file", "directory", "empty directory", "nothing"} {
		for _, asJSON := range []bool{false, true} {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatalf("💣 fixture home: %v", err)
			}

			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			moving, destination := filepath.Join(home, "notes.txt"), filepath.Join(home, "destination")
			for path, contents := range map[string]string{moving: "moving", destination: "first occupant"} {
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatalf("💣 fixture file: %v", err)
				}
			}

			secondOccupant, refusedPath := "", destination

			switch replacement {
			case "file":
				secondOccupant = destination
			case "directory":
				secondOccupant = filepath.Join(destination, filepath.Base(moving))
				refusedPath = secondOccupant
			}

			var results, question bytes.Buffer

			terminal := Terminal{Input: strings.NewReader("y\n"), Output: &results, JSON: asJSON, Errors: replacingWriter{
				test: t, question: &question, path: destination, secondOccupant: secondOccupant, leavesDirectory: strings.HasSuffix(replacement, "directory"),
			}}

			err = terminal.Execute(t.Context(), &saferm.Request{Command: saferm.Move, Source: moving, Destination: destination, Reason: "replace"})
			if !errors.Is(err, errs.ErrFileChanged) || errors.Is(err, errs.ErrCommandUnfinished) || !strings.Contains(fmt.Sprint(err), strconv.Quote(refusedPath)) || results.Len() != 0 {
				t.Errorf("✗ %s, JSON %t: answer for a target that changed: %v, %q", replacement, asJSON, err, results.String())
			}

			history, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
			if err != nil || len(history.Actions) != 0 {
				t.Errorf("✗ %s, JSON %t: a stale answer changed history: %+v, %v", replacement, asJSON, history.Actions, err)
			}

			if kept, err := os.ReadFile(moving); err != nil || string(kept) != "moving" {
				t.Errorf("✗ %s, JSON %t: a stale answer changed the moving file: %q, %v", replacement, asJSON, kept, err)
			}

			switch replacement {
			case "empty directory":
				if directoryEntries, err := os.ReadDir(destination); err != nil || len(directoryEntries) != 0 {
					t.Errorf("✗ JSON %t: the empty directory received an item: %v, %v", asJSON, directoryEntries, err)
				}
			case "nothing":
				if _, err := os.Lstat(destination); !os.IsNotExist(err) {
					t.Errorf("✗ JSON %t: a stale answer put an item at the free path: %v", asJSON, err)
				}
			default:
				if kept, err := os.ReadFile(secondOccupant); err != nil || string(kept) != "other occupant" {
					t.Errorf("✗ %s, JSON %t: a stale answer changed %q: %q, %v", replacement, asJSON, secondOccupant, kept, err)
				}
			}

			if !asJSON {
				continue
			}

			var decodedQuestion map[string]any
			if err := json.Unmarshal(question.Bytes(), &decodedQuestion); err != nil || len(decodedQuestion) != 3 || decodedQuestion["path"] != destination || decodedQuestion["defaultYes"] != false || decodedQuestion["prompt"] == "" {
				t.Errorf("✗ %s: JSON question: %q, %v", replacement, question.String(), err)
			}
		}
	}

	if !t.Failed() {
		t.Log("✓ an answer covers only the unchanged item that the question was about")
	}
}

// TestRefusedList verifies invariant #4: Refused lists.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A list request whose status filter is a word that names no status returns
// the invalid-input error and writes nothing to the output, as text and as
// JSON.
func TestRefusedList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, asJSON := range []bool{false, true} {
		var listed bytes.Buffer
		if err := (Terminal{Output: &listed, JSON: asJSON}).ListActions(t.Context(), &saferm.Request{Command: saferm.List, Status: "unfinished"}, 3); !errors.Is(err, errs.ErrInputInvalid) || listed.Len() != 0 {
			t.Errorf("✗ list with an unknown status, JSON %t: %q, %v", asJSON, listed.String(), err)
		}
	}

	if !t.Failed() {
		t.Log("✓ a refused list writes nothing")
	}
}

// FuzzConfirmation checks invariant #5: Confirmation parsing.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// Arbitrary first-line answers follow yes/no/default semantics; EOF never gives
// consent. Valid Unicode paths, including template syntax and dollar signs,
// stay literal in rendered text and decoded JSON prompts.
func FuzzConfirmation(f *testing.F) {
	for _, answer := range []string{"y\n", "YES\n", "yes", "", "\n", "n\ny\n"} {
		f.Add(answer, "/original/$&/{{.Path}}", false, false)
		f.Add(answer, "/original/$&/{{.Path}}", true, true)
	}

	f.Fuzz(func(t *testing.T, answer, path string, defaultYes, asJSON bool) {
		if len(answer) > 4096 || len(path) > 4096 || !utf8.ValidString(path) {
			return
		}

		var promptOutput bytes.Buffer

		terminal := Terminal{Input: strings.NewReader(answer), Errors: &promptOutput, JSON: asJSON}
		confirmation := saferm.Confirmation{Prompt: appstrings.Text("prompt.restoreOverwrite"), Path: path, DefaultYes: defaultYes}
		approved, err := terminal.confirm(t.Context(), confirmation)
		answerLine, _, completeLine := strings.Cut(answer, "\n")
		normalizedAnswer := strings.ToLower(strings.TrimSpace(answerLine))

		validApproval := completeLine && (normalizedAnswer == "y" || normalizedAnswer == "yes" || (normalizedAnswer == "" && defaultYes))
		if err != nil || approved != validApproval {
			t.Errorf("✗ confirmation %q with default %v: %v, %v", answer, defaultYes, approved, err)
		}

		renderedPrompt := promptOutput.String()

		if asJSON {
			var decoded saferm.Confirmation
			if err := json.Unmarshal(promptOutput.Bytes(), &decoded); err != nil || decoded.Path != path {
				t.Errorf("✗ JSON path changed: %+v, %v", decoded, err)
			}

			renderedPrompt = decoded.Prompt
		}

		literalPrompt := strings.Join(strings.Split(confirmation.Prompt, "{{.Path}}"), path)

		hintKey := "prompt.defaultNoHint"
		if defaultYes {
			hintKey = "prompt.defaultYesHint"
		}

		literalPrompt += " " + appstrings.Text(hintKey)
		if renderedPrompt != literalPrompt && renderedPrompt != literalPrompt+"\n" {
			t.Errorf("✗ prompt changed path: %q", renderedPrompt)
		}

		if !t.Failed() {
			t.Log("✓ confirmation preserves paths and requires a complete affirmative answer")
		}
	})
}

// refusingWriter rejects writes to a test stream.
//   - test: the test using the stream
type refusingWriter struct {
	test *testing.T
}

// Write refuses the bytes with the closed-pipe error.
func (writer refusingWriter) Write([]byte) (int, error) {
	writer.test.Helper()

	return 0, io.ErrClosedPipe
}

// interruptingWriter cancels the command when it receives a confirmation prompt.
//   - test: the test using the stream
//   - interrupt: cancels the command context
type interruptingWriter struct {
	test      *testing.T
	interrupt context.CancelFunc
}

// Write accepts the bytes and interrupts the command.
func (writer interruptingWriter) Write(question []byte) (int, error) {
	writer.test.Helper()
	writer.interrupt()

	return len(question), nil
}

// replacingWriter changes the occupant of the target path when it receives a
// confirmation prompt.
//   - test: the test that reports filesystem errors
//   - question: buffer for the prompt
//   - path: the original occupant’s path
//   - secondOccupant: path for the replacement file, or empty to omit it
//   - leavesDirectory: whether to create a directory at the original occupant’s path
type replacingWriter struct {
	test            *testing.T
	question        *bytes.Buffer
	path            string
	secondOccupant  string
	leavesDirectory bool
}

// Write changes the occupant at the configured path and writes the supplied prompt to
// the question buffer. It reports filesystem failures to the test. If inspection of the
// original occupant fails, it accepts the prompt without buffering it.
func (writer replacingWriter) Write(question []byte) (int, error) {
	writer.test.Helper()

	firstInfo, err := os.Stat(writer.path)
	if err != nil {
		writer.test.Errorf("✗ inspect the first occupant: %v", err)

		return len(question), nil
	}

	replacement := writer.path + ".replacement"
	if writer.secondOccupant != "" {
		if err := errors.Join(os.WriteFile(replacement, []byte("other occupant"), 0o600), os.Chtimes(replacement, firstInfo.ModTime(), firstInfo.ModTime())); err != nil {
			writer.test.Errorf("✗ create the second occupant: %v", err)
		}
	}

	if writer.secondOccupant != writer.path {
		if err := os.Remove(writer.path); err != nil {
			writer.test.Errorf("✗ remove the first occupant: %v", err)
		}
	}

	if writer.leavesDirectory {
		if err := os.Mkdir(writer.path, 0o700); err != nil {
			writer.test.Errorf("✗ create the directory: %v", err)
		}
	}

	if writer.secondOccupant != "" {
		if err := os.Rename(replacement, writer.secondOccupant); err != nil {
			writer.test.Errorf("✗ place the second occupant: %v", err)
		}
	}

	return writer.question.Write(question)
}
