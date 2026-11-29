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
// With an output stream that refuses every write: a delete that is saved
// pending, a move whose question is declined, and a completed delete each
// return the output error and not the unfinished-command error, and the
// pending action and the completed delete are still recorded. Writing the
// version returns the output error. Writing a failure to an error stream that
// refuses every write returns the output error, in text and in JSON.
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

	if err := (Terminal{Output: refusedOutput}).Version("1.2.3"); !errors.Is(err, errs.ErrOutputWrite) {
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
// A move to an occupied file writes its question, as text and as JSON. While
// the question is open, the occupied path is taken by a different file with
// the same size and modification time, by a directory that holds an item of
// the moving file's name, or by an empty directory, or the occupant is removed
// and nothing takes its place. The answer is yes. The command returns the
// changed-item error and not the unfinished-command error, with the path of
// the item that it would now replace or, when the target is free, the path of
// the question. It writes no result, records no action, and leaves the moving
// file and whatever is at the occupied path as they were. The question
// written as JSON decodes to exactly its prompt, its path, and its default.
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

// refusingWriter is a stream that refuses every write.
type refusingWriter struct {
	// test is the test that uses the stream.
	test *testing.T
}

// Write refuses the bytes with the closed-pipe error.
func (writer refusingWriter) Write([]byte) (int, error) {
	writer.test.Helper()

	return 0, io.ErrClosedPipe
}

// interruptingWriter is an error stream that interrupts the command as soon as
// a question is written to it.
type interruptingWriter struct {
	// test is the test that uses the stream.
	test *testing.T
	// interrupt cancels the command's context.
	interrupt context.CancelFunc
}

// Write accepts the bytes and interrupts the command.
func (writer interruptingWriter) Write(question []byte) (int, error) {
	writer.test.Helper()
	writer.interrupt()

	return len(question), nil
}

// replacingWriter is an error stream that keeps the question written to it
// and, when it is written to, changes what is at its path. It removes the
// occupied file, or puts a second occupant in its place: a different file with
// the first file's size and modification time, or an item inside a directory
// that takes the path. It can also leave an empty directory at the path.
type replacingWriter struct {
	// test is the test that uses the stream.
	test *testing.T
	// question receives the bytes that are written.
	question *bytes.Buffer
	// path is the occupied file that is replaced.
	path string
	// secondOccupant is the file that holds the new contents: the path itself,
	// or an item inside the directory that takes the path. Empty for no second
	// occupant.
	secondOccupant string
	// leavesDirectory says that a directory takes the path.
	leavesDirectory bool
}

// Write keeps the bytes and changes what is at the path.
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
