package output

// Invariants tested:
//  1. Text results: Rendering selects the appropriate template and preserves relevant action data.
//  2. JSON results: Every operation returns machine-readable data in JSON mode.
//  3. Restore results: Multiple actions retain their order and fields in text and JSON.
//  4. Blocker presentation: Text places blocker identity beside review, and JSON preserves its optional reference.
//  5. Linked questions: Prompt templates substitute both action IDs while preserving the literal occupant path.
//  6. Action results: The JSON of a delete, move, dispose, or restore result holds its actions in a list, for one action as for several, with each warning beside them. In text, a warning follows its action.
//  7. List rows: A text list is a line of column headings followed by one line for each action. Under the headings, an action's line holds its ID, its short local request time, the code of its type, its status, its requester, its reason, and its paths, with each value beginning in the terminal column where its heading begins. A delete shows its source, and a move shows its source, an arrow, and its destination. An action with no requester shows the unset marker.
//  8. Shortened list values: A path that is too long for the list loses folders from its middle, where an ellipsis stands: it keeps its leading folder and its last folders while there is room, then its leading folder or its parent alone, then only its name. The two paths of a move share the room of one path, and both keep their entire names while the two names fit it. A name that is too long by itself keeps its beginning and its end around the ellipsis. A reason or a requester that is too long is cut and ends with the ellipsis. A reason that holds a line break stays on the line of its action.
//  9. List room: The paths of an action take at most 80 terminal columns, and a reason or a requester at most 40. A value that takes exactly that much is shown whole.
//  10. Unrecorded results: The text of an action that was never saved shows no action ID and shows where its item is kept, and its JSON keeps every recovery field.
//  11. Failure text: A failure diagnostic shows each quoted value with the value's own characters in text, and its JSON decodes to that same text.
//  12. Recorded failures: A failure that history recorded with an escaped path is shown with the path's own characters in text and in decoded JSON, and the recorded text itself is not changed.
//  13. Repeated paths: A failure names a path once when an operating system error repeats a path that the failure already quotes, and every other cause keeps its whole text.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// TestTextResults verifies invariant #1: Text results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// View includes full action information; list includes source, status, and the
// short local creation time; config exposes unset values and notices use their
// catalog text.
func TestTextResults(t *testing.T) {
	action := store.Action{ID: 42, Type: saferm.Delete, Status: store.Pending, Source: "/source/item", TrashID: "identity", TrashPath: "/historical/trash", Reason: "reason text", Requester: "requester text", Description: "description text", ReviewRule: "**/item", CreatedAt: time.Now().UTC(), InProgress: true}
	for _, command := range []string{saferm.View, saferm.List, saferm.Delete} {
		var buffer bytes.Buffer

		terminal := Terminal{Output: &buffer}
		if err := render(terminal.Output, terminal.JSON, command, &saferm.Result{Actions: []store.Action{action}}); err != nil {
			t.Errorf("✗ rendering %s: %v", command, err)
		}

		for _, value := range []string{action.Source, appstrings.Text("status.2")} {
			if !strings.Contains(buffer.String(), value) {
				t.Errorf("✗ missing result value %q", value)
			}
		}

		if command == saferm.View {
			for _, value := range []string{action.Reason, action.Requester, action.Description, action.TrashID, action.TrashPath, action.ReviewRule} {
				if !strings.Contains(buffer.String(), value) {
					t.Errorf("✗ missing view value %q", value)
				}
			}
		}

		if command == saferm.List && !strings.Contains(buffer.String(), action.CreatedAt.Local().Format(appstrings.Text("display.shortDate"))) {
			t.Error("✗ local date missing")
		}
	}

	var buffer bytes.Buffer

	terminal := Terminal{Output: &buffer, Errors: &buffer}
	if err := render(terminal.Output, terminal.JSON, saferm.Config, &saferm.Result{Config: &config.Settings{}}); err != nil {
		t.Errorf("✗ configuration rendering: %v", err)
	}

	if !strings.Contains(buffer.String(), appstrings.Text("display.unset")) {
		t.Error("✗ omitted configuration not displayed")
	}

	buffer.Reset()

	if err := terminal.Failure(errs.ErrInputMissing); err != nil {
		t.Errorf("✗ failure rendering: %v", err)
	}

	if !strings.Contains(buffer.String(), appstrings.Text("error.inputMissing")) {
		t.Error("✗ failure copy missing")
	}

	if !t.Failed() {
		t.Log("✓ text selects templates and preserves action data")
	}
}

// TestJSONResults verifies invariant #2: JSON results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Lists, actions, purge batches, cleanup counts, configuration, notices, and errors
// produce valid JSON. A viewed action exposes its ID directly, without a wrapper.
func TestJSONResults(t *testing.T) {
	action := store.Action{ID: 42, Type: saferm.Move, Status: store.Completed, Source: "source", Destination: "destination"}
	for _, testCase := range []struct {
		command string
		result  saferm.Result
	}{
		{saferm.List, saferm.Result{Actions: []store.Action{action}}},
		{saferm.View, saferm.Result{Actions: []store.Action{action}}},
		{saferm.Purge, saferm.Result{Actions: []store.Action{action}, Problems: []string{errs.ErrFileMissing.Error()}}},
		{saferm.Cleanup, saferm.Result{Removed: []int64{42}}},
		{saferm.Config, saferm.Result{Config: &config.Settings{}}},
		{saferm.Config, saferm.Result{Notice: appstrings.Text("notice.configExists")}},
	} {
		var buffer bytes.Buffer

		terminal := Terminal{Output: &buffer, Errors: &buffer, JSON: true}
		if err := render(terminal.Output, terminal.JSON, testCase.command, &testCase.result); err != nil || !json.Valid(buffer.Bytes()) {
			t.Errorf("✗ JSON %s: %v, %q", testCase.command, err, buffer.String())
		}

		if testCase.command == saferm.View {
			var decoded store.Action
			if err := json.Unmarshal(buffer.Bytes(), &decoded); err != nil || decoded.ID != action.ID {
				t.Errorf("✗ direct action JSON: %+v, %v", decoded, err)
			}
		}

		buffer.Reset()

		if err := terminal.Failure(errs.ErrInputMissing); err != nil || !json.Valid(buffer.Bytes()) {
			t.Errorf("✗ JSON failure: %v", err)
		}
	}

	if !t.Failed() {
		t.Log("✓ machine-readable command results")
	}
}

// TestRestoreResultOrder verifies invariant #3: Restore results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Restore exposes its occupying delete before the original action. Multiple
// actions use the result's JSON array; each text action keeps its recovery data.
func TestRestoreResultOrder(t *testing.T) {
	deleted := store.Action{ID: 9, Type: saferm.Delete, Status: store.Completed, Source: "/original", TrashID: "preserved-occupant", TrashPath: "/trash"}
	restored := store.Action{ID: 3, Type: saferm.Move, Status: store.Restored, Source: "/original", Destination: "/stored"}
	result := saferm.Result{Actions: []store.Action{deleted, restored}}

	for _, asJSON := range []bool{false, true} {
		var buffer bytes.Buffer

		if err := render(&buffer, asJSON, saferm.Restore, &result); err != nil {
			t.Errorf("✗ restore results: %v", err)
		}

		if asJSON {
			var decoded saferm.Result
			if err := json.Unmarshal(buffer.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded.Actions, result.Actions) {
				t.Errorf("✗ JSON lost action order or fields: %+v, %v", decoded, err)
			}
		} else {
			deletePosition, restorePosition := strings.Index(buffer.String(), deleted.TrashID), strings.Index(buffer.String(), restored.Destination)
			if deletePosition < 0 || restorePosition < deletePosition {
				t.Errorf("✗ text lost ordered recovery locations: %q", buffer.String())
			}
		}
	}

	if !t.Failed() {
		t.Log("✓ multiple restore results retain order and recovery data")
	}
}

// TestBlockerResults verifies invariant #4: Blocker presentation.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Move summaries and details show the blocker after the review rule. The JSON
// of a viewed action stays unwrapped and preserves the reference, while actions
// without blockers omit it. Multiple-action JSON keeps the move before its occupying delete.
func TestBlockerResults(t *testing.T) {
	moved := store.Action{ID: 13, Type: saferm.Move, Status: store.Pending, Source: "/source", Destination: "/destination", BlockerID: 123456789, ReviewRule: "/source"}
	deleted := store.Action{ID: moved.BlockerID, Type: saferm.Delete, Status: store.Pending, Source: "/destination", TrashID: "occupant", ReviewRule: "/destination"}

	for _, command := range []string{saferm.Move, saferm.View} {
		t.Run(command, func(t *testing.T) {
			var rendered bytes.Buffer
			if err := render(&rendered, false, command, &saferm.Result{Actions: []store.Action{moved}}); err != nil {
				t.Errorf("✗ linked text: %v", err)
			}

			blockerPosition := strings.Index(rendered.String(), strconv.FormatInt(moved.BlockerID, 10))

			reviewPosition := strings.LastIndex(rendered.String(), moved.ReviewRule)
			if blockerPosition < 0 || reviewPosition < 0 || blockerPosition < reviewPosition {
				t.Errorf("✗ blocker missing beside review: %q", rendered.String())
			}

			if !t.Failed() {
				t.Log("✓ text associates blocker identity with its move's review")
			}
		})
	}

	for _, action := range []store.Action{moved, deleted} {
		t.Run(action.Type+" JSON", func(t *testing.T) {
			var rendered bytes.Buffer
			if err := render(&rendered, true, saferm.View, &saferm.Result{Actions: []store.Action{action}}); err != nil {
				t.Errorf("✗ linked JSON: %v", err)
			}

			var decoded store.Action
			if err := json.Unmarshal(rendered.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded, action) {
				t.Errorf("✗ direct action JSON lost fields: %+v, %v", decoded, err)
			}

			if strings.Contains(rendered.String(), "blockerID") != (action.BlockerID != 0) {
				t.Errorf("✗ optional blocker JSON is incorrect: %q", rendered.String())
			}

			if !t.Failed() {
				t.Log("✓ single action JSON preserves its optional blocker")
			}
		})
	}

	var rendered bytes.Buffer

	pair := saferm.Result{Actions: []store.Action{moved, deleted}}
	if err := render(&rendered, true, saferm.Move, &pair); err != nil {
		t.Errorf("✗ multiple linked results: %v", err)
	}

	var decoded saferm.Result
	if err := json.Unmarshal(rendered.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded.Actions, pair.Actions) {
		t.Errorf("✗ multiple action JSON lost ordering or fields: %+v, %v", decoded, err)
	}

	if !t.Failed() {
		t.Log("✓ text and JSON preserve blocker relationships and action order")
	}
}

// TestLinkedPrompt verifies invariant #5: Linked questions.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Both combined questions substitute the move/delete IDs and preserve literal
// dollar signs, template braces and quotes in the path without a second pass.
func TestLinkedPrompt(t *testing.T) {
	for _, promptKey := range []string{"prompt.blockedApprove", "prompt.blockedDeny"} {
		t.Run(promptKey, func(t *testing.T) {
			confirmation := saferm.Confirmation{Prompt: appstrings.Text(promptKey), MoveID: 13, BlockerID: 17, Path: `/folder/$& $$ {{.MoveID}} "quoted"`}

			rendered, err := RenderString(confirmation.Prompt, confirmation)
			if err != nil || !strings.Contains(rendered, confirmation.Path) || !strings.Contains(rendered, strconv.FormatInt(confirmation.MoveID, 10)) || !strings.Contains(rendered, strconv.FormatInt(confirmation.BlockerID, 10)) {
				t.Errorf("✗ combined prompt lost literal values: %q, %v", rendered, err)
			}

			if !t.Failed() {
				t.Log("✓ linked prompt substitutes IDs and retains the complete path")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ both linked questions preserve their metadata")
	}
}

// TestActionResults verifies invariant #6: Action results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The JSON of a delete, move, dispose, or restore result with one action is an
// object whose only field is the list that holds the action. A result with
// two warnings has one more field, the list that holds both. The text of a
// delete result with a warning shows the warning after the action.
func TestActionResults(t *testing.T) {
	pendingDelete := store.Action{ID: 21, Type: saferm.Delete, Status: store.Pending, Source: "/source/old", TrashID: "identity", ReviewRule: "*.pem"}
	warning := fmt.Sprintf(appstrings.Text("warning.unreadable"), "/source/old/locked")
	warnedResult := saferm.Result{Actions: []store.Action{pendingDelete}, Problems: []string{warning, fmt.Sprintf(appstrings.Text("warning.unreadable"), "/source/old/sealed")}}

	for _, command := range []string{saferm.Delete, saferm.Move, saferm.Dispose, saferm.Restore} {
		for _, result := range []saferm.Result{{Actions: []store.Action{pendingDelete}}, warnedResult} {
			var renderedJSON bytes.Buffer
			if err := render(&renderedJSON, true, command, &result); err != nil {
				t.Errorf("✗ %s JSON: %v", command, err)
			}

			var resultFields map[string]json.RawMessage

			var decodedResult saferm.Result
			if err := errors.Join(json.Unmarshal(renderedJSON.Bytes(), &resultFields), json.Unmarshal(renderedJSON.Bytes(), &decodedResult)); err != nil {
				t.Errorf("✗ %s JSON is not a result: %q, %v", command, renderedJSON.String(), err)
			}

			fieldNames := []string{"actions"}
			if len(result.Problems) > 0 {
				fieldNames = append(fieldNames, "problems")
			}

			if !reflect.DeepEqual(decodedResult, result) || !slices.Equal(slices.Sorted(maps.Keys(resultFields)), fieldNames) {
				t.Errorf("✗ %s JSON is not the list of actions with its warnings: %q", command, renderedJSON.String())
			}
		}
	}

	var renderedText bytes.Buffer
	if err := render(&renderedText, false, saferm.Delete, &warnedResult); err != nil {
		t.Errorf("✗ warning text: %v", err)
	}

	sourcePosition, warningPosition := strings.Index(renderedText.String(), pendingDelete.Source), strings.Index(renderedText.String(), warning)
	if sourcePosition < 0 || warningPosition < sourcePosition {
		t.Errorf("✗ text lost the warning after its action: %q", renderedText.String())
	}

	if !t.Failed() {
		t.Log("✓ action results list their actions in JSON, and a warning accompanies its action")
	}
}

// TestListRows verifies invariant #7: List rows.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A list of a move and a pending delete is a line of the seven catalog
// headings followed by one line for each action, in the order given, and
// nothing else. Read by the terminal columns where the headings begin, the
// line of an action holds exactly the action's ID, its creation time in the
// catalog's short local form, the catalog code of its type, the name of its
// status, its requester, its reason, and its paths. The move's paths are its
// source, the catalog arrow, and its destination, and the delete's path is
// its source. The move's requester and reason are of wide characters, and the
// values after them still begin under their headings. The delete has no
// requester and shows the unset marker. A list without actions is one line of
// text that holds no heading.
func TestListRows(t *testing.T) {
	created := time.Date(2026, time.March, 9, 14, 5, 0, 0, time.UTC)
	moved := store.Action{ID: 47, Type: saferm.Move, Status: store.Completed, Source: filepath.FromSlash("/home/ann/draft.txt"), Destination: filepath.FromSlash("/home/ann/kept/draft.txt"), Reason: "整理 草稿", Requester: "代理 一号", CreatedAt: created}
	deleted := store.Action{ID: 46, Type: saferm.Delete, Status: store.Pending, Source: filepath.FromSlash("/home/ann/old draft.txt"), TrashPath: filepath.FromSlash("/home/ann/.saferm/trash"), TrashID: "0f5c1a52-trash-item", Reason: "remove the stale draft", CreatedAt: created.Add(-time.Hour)}

	var listText bytes.Buffer
	if err := render(&listText, false, saferm.List, &saferm.Result{Actions: []store.Action{moved, deleted}}); err != nil {
		t.Errorf("✗ list text: %v", err)
	}

	shortDate := appstrings.Text("display.shortDate")
	wantRows := [][]string{
		{"47", moved.CreatedAt.Local().Format(shortDate), appstrings.Text("listType.move"), appstrings.Text("status.1"), moved.Requester, moved.Reason, moved.Source + " " + appstrings.Text("list.to") + " " + moved.Destination},
		{"46", deleted.CreatedAt.Local().Format(shortDate), appstrings.Text("listType.delete"), appstrings.Text("status.2"), appstrings.Text("display.unset"), deleted.Reason, deleted.Source},
	}

	if listedRows := listRows(t, listText.String()); !reflect.DeepEqual(listedRows, wantRows) {
		t.Errorf("✗ list rows: got %q, want %q", listedRows, wantRows)
	}

	listText.Reset()

	if err := render(&listText, false, saferm.List, &saferm.Result{Actions: []store.Action{}}); err != nil || strings.Count(listText.String(), "\n") != 1 || strings.Contains(listText.String(), appstrings.Text("listHeading.reason")) {
		t.Errorf("✗ list without actions: %q, %v", listText.String(), err)
	}

	if !t.Failed() {
		t.Log("✓ a text list shows each action on one line under the headings")
	}
}

// TestListShortening verifies invariant #8: Shortened list values.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A list of three deletes and five moves has one line for each action. The
// first delete has a path of more than 150 characters and a reason and a
// requester of more than 60 words. Its path is shown as its leading folder,
// the catalog ellipsis, and an end of the path that holds its parent and its
// name, and its reason and requester are each a beginning of their text and
// the ellipsis. The first move has two such paths and shows each with
// folders left out of its middle and with its entire name. Its reason holds a
// line break and a tab, and is on the line of the move with one space in
// place of each. The second delete lies in a parent whose name alone is too
// long, and its path is shown as its leading folder, the ellipsis, and its
// name. The second and the third move have a name of 44 characters at one
// end and a short name at the other, and each shows both names whole. The
// third delete has a name of more than 200 characters, and its path is shown
// as a beginning of the name, the ellipsis, and an end of the name. The
// fourth move has two such names and shows each of them in that way. The
// fifth move has a short source and a destination with such a name: its
// source is shown as its name, and its destination as a beginning of the
// name, the ellipsis, and an end of the name.
func TestListShortening(t *testing.T) {
	separator, arrow, ellipsis := string(filepath.Separator), " "+appstrings.Text("list.to")+" ", appstrings.Text("list.ellipsis")
	leadingFolder := filepath.FromSlash("/Users/")
	longDirectory := filepath.FromSlash("/Users/reader/client engagements/" + strings.Repeat("supporting material/", 5) + "final versions/")
	longWords := strings.Repeat("archive the chart because the quarterly review closed ", 8) + "today"
	longName := strings.Repeat("a very long name ", 12) + "chart.png"
	mediumName, shortName := "quarterly purchasing summary 2026 draft.xlsx", "new.xls"
	longParent := filepath.FromSlash("/Users/reader/" + strings.Repeat("correspondence ", 6) + "archive/")
	shortSource := filepath.FromSlash("/tmp/a.png")

	actions := []store.Action{
		{Type: saferm.Delete, Source: longDirectory + "summary chart.png", Reason: longWords, Requester: longWords},
		{Type: saferm.Move, Source: longDirectory + "moving chart.png", Destination: longDirectory + "archived chart.png", Reason: "archive the chart\nfor the\treview"},
		{Type: saferm.Delete, Source: longParent + "letter.txt", Reason: "remove the letter"},
		{Type: saferm.Move, Source: longDirectory + mediumName, Destination: longDirectory + shortName, Reason: "rename the summary"},
		{Type: saferm.Move, Source: longDirectory + shortName, Destination: longDirectory + mediumName, Reason: "rename the summary"},
		{Type: saferm.Delete, Source: longDirectory + longName, Reason: "remove the chart"},
		{Type: saferm.Move, Source: longDirectory + longName, Destination: longDirectory + "renamed " + longName, Reason: "rename the chart"},
		{Type: saferm.Move, Source: shortSource, Destination: longDirectory + longName, Reason: "rename the chart"},
	}
	for actionIndex := range actions {
		actions[actionIndex].ID, actions[actionIndex].Status, actions[actionIndex].CreatedAt = int64(actionIndex+1), store.Completed, time.Now()
	}

	var listText bytes.Buffer
	if err := render(&listText, false, saferm.List, &saferm.Result{Actions: actions}); err != nil {
		t.Errorf("✗ list text: %v", err)
	}

	listedRows := listRows(t, listText.String())
	if len(listedRows) != len(actions) {
		t.Fatalf("💣 the list does not hold eight rows to inspect: %q", listText.String())
	}

	shownPaths := make([][2]string, 0, len(listedRows))
	for _, rowCells := range listedRows {
		shownSource, shownDestination, _ := strings.Cut(rowCells[6], arrow)
		shownPaths = append(shownPaths, [2]string{shownSource, shownDestination})
	}

	if longPath := shownPaths[0][0]; !strings.HasPrefix(longPath, leadingFolder+ellipsis+separator) || !strings.HasSuffix(longPath, separator+"final versions"+separator+"summary chart.png") || !isStrippedPath(t, longPath, actions[0].Source) {
		t.Errorf("✗ a long path: %q", longPath)
	}

	assertShortenedWords(t, listedRows[0][4], actions[0].Requester)
	assertShortenedWords(t, listedRows[0][5], actions[0].Reason)

	if !isStrippedPath(t, shownPaths[1][0], actions[1].Source) || !isStrippedPath(t, shownPaths[1][1], actions[1].Destination) {
		t.Errorf("✗ the long paths of a move: %q", listedRows[1][6])
	}

	if listedRows[1][5] != "archive the chart for the review" {
		t.Errorf("✗ a reason with a line break and a tab: %q", listedRows[1][5])
	}

	if shownPaths[2][0] != leadingFolder+ellipsis+separator+"letter.txt" {
		t.Errorf("✗ a path in a parent that is too long: %q", shownPaths[2][0])
	}

	if !strings.HasSuffix(shownPaths[3][0], mediumName) || !strings.HasSuffix(shownPaths[3][1], shortName) || !strings.HasSuffix(shownPaths[4][0], shortName) || !strings.HasSuffix(shownPaths[4][1], mediumName) {
		t.Errorf("✗ a move whose two names fit: %q and %q", listedRows[3][6], listedRows[4][6])
	}

	if !isCutName(t, shownPaths[5][0], longName) || !isCutName(t, shownPaths[6][0], longName) || !isCutName(t, shownPaths[6][1], "renamed "+longName) {
		t.Errorf("✗ names that are too long: %q and %q", listedRows[5][6], listedRows[6][6])
	}

	if shownPaths[7][0] != filepath.Base(shortSource) || !isCutName(t, shownPaths[7][1], longName) {
		t.Errorf("✗ a short path beside a name that is too long: %q", listedRows[7][6])
	}

	if !t.Failed() {
		t.Log("✓ long paths, reasons, and requesters are shortened on the line of their action")
	}
}

// TestListRoom verifies invariant #9: List room.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A delete whose path takes exactly 80 columns shows the path whole, and one
// whose path takes 81 shows a shortened path of at most 80. A move whose
// source, catalog arrow, and destination take exactly 80 columns shows both
// paths whole, and one that takes 81 shows paths of at most 80 together with
// the arrow. A reason and a requester of exactly 40 characters are shown
// whole, and ones of 41 are cut to exactly 40 columns that end with the
// catalog ellipsis.
func TestListRoom(t *testing.T) {
	arrow := " " + appstrings.Text("list.to") + " "
	directory, shortSource := filepath.FromSlash("/Users/reader/reports/"), filepath.FromSlash("/tmp/a.png")
	fittingPath := directory + strings.Repeat("p", 80-len(directory))
	fittingDestination := directory + strings.Repeat("d", 80-len(shortSource)-len(arrow)-len(directory))
	fittingWords := strings.Repeat("fits ", 7) + "whole"

	actions := []store.Action{
		{ID: 1, Type: saferm.Delete, Status: store.Completed, Source: fittingPath, Reason: fittingWords, Requester: fittingWords, CreatedAt: time.Now()},
		{ID: 2, Type: saferm.Delete, Status: store.Completed, Source: fittingPath + "p", Reason: fittingWords + "s", Requester: fittingWords + "s", CreatedAt: time.Now()},
		{ID: 3, Type: saferm.Move, Status: store.Completed, Source: shortSource, Destination: fittingDestination, Reason: "keep the report", CreatedAt: time.Now()},
		{ID: 4, Type: saferm.Move, Status: store.Completed, Source: shortSource, Destination: fittingDestination + "d", Reason: "keep the report", CreatedAt: time.Now()},
	}

	var listText bytes.Buffer
	if err := render(&listText, false, saferm.List, &saferm.Result{Actions: actions}); err != nil {
		t.Errorf("✗ list text: %v", err)
	}

	listedRows := listRows(t, listText.String())
	if len(listedRows) != len(actions) {
		t.Fatalf("💣 the list does not hold four rows to inspect: %q", listText.String())
	}

	if len(fittingPath) != 80 || len(fittingWords) != 40 || listedRows[0][6] != fittingPath || listedRows[0][5] != fittingWords || listedRows[0][4] != fittingWords {
		t.Errorf("✗ values that take exactly the room: %q", listedRows[0])
	}

	if widerPath := listedRows[1][6]; len(widerPath) > 80 || !isStrippedPath(t, widerPath, actions[1].Source) {
		t.Errorf("✗ a path of 81 columns: %q", widerPath)
	}

	for _, cutWords := range []string{listedRows[1][4], listedRows[1][5]} {
		if len(cutWords) != 40 {
			t.Errorf("✗ words of 41 characters take %d columns: %q", len(cutWords), cutWords)
		}

		assertShortenedWords(t, cutWords, fittingWords+"s")
	}

	if listedRows[2][6] != shortSource+arrow+fittingDestination || len(listedRows[2][6]) != 80 {
		t.Errorf("✗ a move that takes exactly the room: %q", listedRows[2][6])
	}

	if widerMove := listedRows[3][6]; len(widerMove) > 80 || widerMove == shortSource+arrow+fittingDestination+"d" || !strings.HasSuffix(widerMove, filepath.Base(fittingDestination)+"d") {
		t.Errorf("✗ a move of 81 columns: %q", widerMove)
	}

	if !t.Failed() {
		t.Log("✓ paths take at most 80 columns, and a reason or a requester at most 40")
	}
}

// TestUnrecordedResult verifies invariant #10: Unrecorded results.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The text of a completed delete that has no ID, as returned when its record
// could not be saved, shows the source, the trash item, and the recorded trash
// directory. The text of the same delete once saved shows its ID, and the
// unsaved text is not that text with an ID of zero in the ID's place. As JSON,
// the unsaved delete and the saved delete each decode to exactly the action
// that was rendered, alone and inside a result.
func TestUnrecordedResult(t *testing.T) {
	unrecorded := store.Action{Type: saferm.Delete, Status: store.Completed, Source: "/home/reader/occupant", TrashID: "kept-item", TrashPath: "/home/reader/.saferm/trash"}
	recorded := unrecorded
	recorded.ID = 73

	var unrecordedText, recordedText bytes.Buffer
	if err := errors.Join(render(&unrecordedText, false, saferm.Move, &saferm.Result{Actions: []store.Action{unrecorded}}), render(&recordedText, false, saferm.Move, &saferm.Result{Actions: []store.Action{recorded}})); err != nil {
		t.Errorf("✗ action results: %v", err)
	}

	for _, shownValue := range []string{unrecorded.Source, unrecorded.TrashID, unrecorded.TrashPath} {
		if !strings.Contains(unrecordedText.String(), shownValue) {
			t.Errorf("✗ unrecorded result lacks %q: %q", shownValue, unrecordedText.String())
		}
	}

	if !strings.Contains(recordedText.String(), "73") {
		t.Errorf("✗ saved result lacks its ID: %q", recordedText.String())
	}

	if zeroHeading, _, _ := strings.Cut(strings.ReplaceAll(recordedText.String(), "73", "0"), "\n"); strings.Contains(unrecordedText.String(), zeroHeading) {
		t.Errorf("✗ unrecorded result reports an ID that was never assigned: %q", unrecordedText.String())
	}

	for _, jsonCase := range []struct {
		command string
		action  store.Action
	}{{saferm.Move, unrecorded}, {saferm.View, unrecorded}, {saferm.Move, recorded}, {saferm.List, recorded}} {
		var renderedJSON bytes.Buffer
		if err := render(&renderedJSON, true, jsonCase.command, &saferm.Result{Actions: []store.Action{jsonCase.action}}); err != nil {
			t.Errorf("✗ %s JSON: %v", jsonCase.command, err)
		}

		var decodedAction store.Action
		if err := json.Unmarshal(extractAction(t, renderedJSON.Bytes()), &decodedAction); err != nil || !reflect.DeepEqual(decodedAction, jsonCase.action) {
			t.Errorf("✗ %s JSON lost fields of the action: %+v, %v", jsonCase.command, decodedAction, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ an unsaved action shows its recovery location and no ID")
	}
}

// TestFailureText verifies invariant #11: Failure text.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A failure that quotes a Windows path with spaces is written in text with
// that path between quotation marks and single backslashes, followed by its
// cause. Two joined failures are written one per line. The same failures
// written as JSON decode to exactly the text form.
func TestFailureText(t *testing.T) {
	windowsPath := `C:\Users\A Reader\My Documents\notes.txt`
	failure := errors.Join(fmt.Errorf("%q: %w", windowsPath, errs.ErrFileExists), fmt.Errorf("%d: %w", 1156, errs.ErrActionMissing))
	literalText := `"` + windowsPath + `": ` + errs.ErrFileExists.Error() + "\n1156: " + errs.ErrActionMissing.Error()

	var failureText, failureJSON bytes.Buffer
	if err := (Terminal{Errors: &failureText}).Failure(failure); err != nil || failureText.String() != literalText+"\n" {
		t.Errorf("✗ failure text: %q, %v; want %q", failureText.String(), err, literalText)
	}

	var decoded struct {
		Error string `json:"error"`
	}

	if err := errors.Join((Terminal{Errors: &failureJSON, JSON: true}).Failure(failure), json.Unmarshal(failureJSON.Bytes(), &decoded)); err != nil || decoded.Error != literalText {
		t.Errorf("✗ failure JSON: %q, %v; want %q", decoded.Error, err, literalText)
	}

	if !t.Failed() {
		t.Log("✓ failure diagnostics show literal values in text and JSON")
	}
}

// TestRecordedFailures verifies invariant #12: Recorded failures.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A failed delete whose recorded failure quotes a Windows path in escaped
// form, as SafeRM records it, shows that path with single backslashes in the
// text of view, and the failure field of its JSON decodes to the same text,
// from view and from list. One path holds letters after its backslashes that
// would stand for a tab and a line break in escaped text. The action that was
// rendered still holds its recorded text.
func TestRecordedFailures(t *testing.T) {
	for _, windowsPath := range []string{`C:\Users\A Reader\notes.txt`, `C:\temp\new.txt`} {
		recordedFailure := fmt.Errorf("%q: %w", windowsPath, errs.ErrFileTransfer).Error()
		literalFailure := `"` + windowsPath + `": ` + errs.ErrFileTransfer.Error()

		failed := store.Action{ID: 5, Type: saferm.Delete, Status: store.Failed, Source: windowsPath, Failure: recordedFailure}
		result := saferm.Result{Actions: []store.Action{failed}}

		var viewText bytes.Buffer
		if err := render(&viewText, false, saferm.View, &result); err != nil || !strings.Contains(viewText.String(), literalFailure) {
			t.Errorf("✗ text of %q: %q, %v", recordedFailure, viewText.String(), err)
		}

		for _, command := range []string{saferm.View, saferm.List} {
			var renderedJSON bytes.Buffer
			if err := render(&renderedJSON, true, command, &result); err != nil {
				t.Errorf("✗ %s JSON: %v", command, err)
			}

			var decodedAction store.Action
			if err := json.Unmarshal(extractAction(t, renderedJSON.Bytes()), &decodedAction); err != nil || decodedAction.Failure != literalFailure {
				t.Errorf("✗ %s JSON failure of %q: %q, %v", command, recordedFailure, decodedAction.Failure, err)
			}
		}

		if result.Actions[0].Failure != recordedFailure {
			t.Errorf("✗ rendering changed the recorded failure: %q", result.Actions[0].Failure)
		}
	}

	if !t.Failed() {
		t.Log("✓ recorded failures show literal paths")
	}
}

// TestRepeatedPaths verifies invariant #13: Repeated paths.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The transfer check of a missing file fails with an operating system error
// that names the file's path after the check has quoted it. The written
// failure holds the path once, between quotation marks, then the inspection
// error, then the system's reason. Joined with a failure to record a change
// that already happened and with the same operating system error under a
// cause that quotes no path, in either order, the diagnostic holds one line
// for each cause: the shortened failure, the recording failure whole, and the
// unquoted system error whole, with its path. The JSON diagnostic decodes to
// the same text.
func TestRepeatedPaths(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing file.txt")

	_, inspectErr := filesystem.CheckTransfer(missing, missing+" moved", false)

	var systemErr *fs.PathError
	if !errors.As(inspectErr, &systemErr) {
		t.Fatalf("💣 the transfer check returned no system error: %v", inspectErr)
	}

	inspectText := `"` + missing + `": ` + errs.ErrFileInspect.Error() + ": " + systemErr.Err.Error()
	recordingErr := fmt.Errorf("%d: %w", 41, errs.ErrDatabaseResult)
	unquotedErr := fmt.Errorf("%w: %w", errs.ErrConfigRead, systemErr)

	for _, failureCase := range []struct {
		failure error
		text    string
	}{
		{inspectErr, inspectText},
		{errors.Join(inspectErr, recordingErr, unquotedErr), inspectText + "\n" + recordingErr.Error() + "\n" + unquotedErr.Error()},
		{errors.Join(recordingErr, inspectErr), recordingErr.Error() + "\n" + inspectText},
	} {
		var failureText, failureJSON bytes.Buffer
		if err := (Terminal{Errors: &failureText}).Failure(failureCase.failure); err != nil || failureText.String() != failureCase.text+"\n" {
			t.Errorf("✗ failure text: %q, %v; want %q", failureText.String(), err, failureCase.text)
		}

		var decoded struct {
			Error string `json:"error"`
		}

		if err := errors.Join((Terminal{Errors: &failureJSON, JSON: true}).Failure(failureCase.failure), json.Unmarshal(failureJSON.Bytes(), &decoded)); err != nil || decoded.Error != failureCase.text {
			t.Errorf("✗ failure JSON: %q, %v; want %q", decoded.Error, err, failureCase.text)
		}
	}

	if !strings.Contains(unquotedErr.Error(), missing) {
		t.Errorf("✗ the unquoted system error lost its path: %v", unquotedErr)
	}

	if !t.Failed() {
		t.Log("✓ a failure names each path once and keeps every cause")
	}
}

// listRows returns the cells of each line of a text list after its line of
// headings. A cell is the text that a line holds from the terminal column
// where its catalog heading begins to the column where the next heading
// begins, without the spaces after it. The column of a character is the
// width of the text before it, in which a wide character takes two columns.
func listRows(t *testing.T, listText string) [][]string {
	t.Helper()

	listLines := strings.Split(strings.TrimSuffix(listText, "\n"), "\n")
	columnStarts, searchStart := make([]int, 0, 7), 0

	for _, headingKey := range []string{"listHeading.id", "listHeading.date", "listHeading.type", "listHeading.status", "listHeading.requester", "listHeading.reason", "listHeading.paths"} {
		heading := appstrings.Text(headingKey)

		headingOffset := strings.Index(listLines[0][searchStart:], heading)
		if headingOffset < 0 {
			t.Fatalf("💣 the list has no heading %q to read its rows by: %q", heading, listText)
		}

		columnStarts = append(columnStarts, runewidth.StringWidth(listLines[0][:searchStart+headingOffset]))
		searchStart += headingOffset + len(heading)
	}

	listedRows := make([][]string, 0, len(listLines)-1)

	for _, listLine := range listLines[1:] {
		rowCells, columnIndex := make([]string, len(columnStarts)), 0

		for characterOffset, character := range listLine {
			for columnIndex+1 < len(columnStarts) && runewidth.StringWidth(listLine[:characterOffset]) >= columnStarts[columnIndex+1] {
				columnIndex++
			}

			rowCells[columnIndex] += string(character)
		}

		for cellIndex := range rowCells {
			rowCells[cellIndex] = strings.TrimRight(rowCells[cellIndex], " ")
		}

		listedRows = append(listedRows, rowCells)
	}

	return listedRows
}

// isStrippedPath reports whether the shown text is the path with folders left
// out of its middle: shorter than the path, and made of a beginning of the
// path that is empty or ends with a separator, the catalog ellipsis, and an
// end of the path that begins with a separator and holds the path's entire
// name.
func isStrippedPath(t *testing.T, shown, path string) bool {
	t.Helper()

	separator := string(filepath.Separator)

	for _, parts := range ellipsisParts(t, shown) {
		beginning, ending := parts[0], parts[1]
		keepsWholeFolders := beginning == "" || strings.HasSuffix(beginning, separator)

		if len(shown) < len(path) && keepsWholeFolders && strings.HasPrefix(path, beginning) && strings.HasPrefix(ending, separator) && strings.HasSuffix(path, ending) && strings.HasSuffix(ending, separator+filepath.Base(path)) {
			return true
		}
	}

	return false
}

// isCutName reports whether the shown text is the name with its middle left
// out: shorter than the name, and made of a beginning of the name, the
// catalog ellipsis, and an end of the name, neither of them empty.
func isCutName(t *testing.T, shown, name string) bool {
	t.Helper()

	for _, parts := range ellipsisParts(t, shown) {
		if parts[0] != "" && parts[1] != "" && len(shown) < len(name) && strings.HasPrefix(name, parts[0]) && strings.HasSuffix(name, parts[1]) {
			return true
		}
	}

	return false
}

// ellipsisParts returns, for each place where the shown text holds the
// catalog ellipsis, the text before that place and the text after it. A text
// with dots beside its ellipsis has more than one such place.
func ellipsisParts(t *testing.T, shown string) [][2]string {
	t.Helper()

	ellipsis := appstrings.Text("list.ellipsis")

	var parts [][2]string

	for searchStart := 0; searchStart+len(ellipsis) <= len(shown); searchStart++ {
		if strings.HasPrefix(shown[searchStart:], ellipsis) {
			parts = append(parts, [2]string{shown[:searchStart], shown[searchStart+len(ellipsis):]})
		}
	}

	return parts
}

// assertShortenedWords fails the test unless the shown text is shorter than
// the words and is made of a beginning of the words and the catalog ellipsis.
func assertShortenedWords(t *testing.T, shown, words string) {
	t.Helper()

	beginning, isShortened := strings.CutSuffix(shown, appstrings.Text("list.ellipsis"))
	if !isShortened || beginning == "" || len(shown) >= len(words) || !strings.HasPrefix(words, beginning) {
		t.Errorf("✗ %q is not a shortened form of the words %q", shown, words)
	}
}

// extractAction returns the JSON of the single action that a rendered result
// holds: the result itself, the only element of an array, or the only element
// of its actions list.
func extractAction(t *testing.T, renderedJSON []byte) []byte {
	t.Helper()

	var actionList []json.RawMessage
	if err := json.Unmarshal(renderedJSON, &actionList); err == nil && len(actionList) == 1 {
		return actionList[0]
	}

	var actionResult struct {
		Actions []json.RawMessage `json:"actions"`
	}

	if err := json.Unmarshal(renderedJSON, &actionResult); err == nil && len(actionResult.Actions) == 1 {
		return actionResult.Actions[0]
	}

	return renderedJSON
}
