package output

// Invariants tested:
//  1. Unusual list values: Whatever an action's values hold, the action takes one line of the text list with each cell under its heading. An absent reason or requester shows the unset marker, and a requester of whitespace only leaves its cell empty. A path keeps its entire name unless the name alone is too long for the list; such a name keeps its beginning and its end around the ellipsis, wherever its path lies.
//  2. List failures: A list whose action has no known type, and a list written to a stream that refuses every write, each return an error, and the first writes nothing.
//  3. Control characters in paths: A line break, a tab, or another control character in a path is shown as its backslash escape, so the action still takes one line and its paths at most 80 terminal columns.
//  4. Arbitrary list values: Whatever printable text the paths, the reason, and the requester of a delete and of a move hold, each action takes one line under the headings. A path is shown whole or with folders left out of its middle, or as its name, whole or with its middle left out. A reason and a requester have each run of spaces as one space, whole or cut and ended with the ellipsis. The paths of an action take at most 80 terminal columns, and a reason or a requester at most 40.

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// TestListUnusualValues verifies invariant #1: Unusual list values.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Each case lists one delete, and its text is the line of headings and one
// line for the delete. A delete with no reason and no requester shows the
// unset marker for both. A requester of spaces and a tab leaves its cell
// empty, and the path and the reason after it are still under their headings.
// A reason and a requester that hold tabs and line breaks show one space in
// place of each. A short path with two and three spaces in a row keeps every
// space. A name of 120 characters is shown as a beginning of the name, the
// ellipsis, and an end of the name, whether its path lies directly under the
// root, has two names, or is deep. A path of more than five thousand
// characters and a path of wide characters are shown with folders left out
// of their middle and with their entire name. Their reasons and requesters,
// of more than a thousand words and of wide characters, are each a beginning
// of their text and the ellipsis.
func TestListUnusualValues(t *testing.T) {
	unsetMarker, longName := appstrings.Text("display.unset"), strings.Repeat("n", 120)
	deepDirectory := filepath.FromSlash("/Users/reader/" + strings.Repeat("a long folder name/", 300))
	longWords := strings.Repeat("relocate the archive ", 400) + "today"
	wideDirectory := filepath.FromSlash("/用户/读者/" + strings.Repeat("界界 界界/", 30))
	wideWords := strings.Repeat("整理 文件 ", 40) + "今天"
	spacedPath := filepath.FromSlash("/home/ann/two  spaces/a   file.txt")

	const wholePath, strippedPath, cutName = "whole", "stripped", "cut name"

	for _, listed := range []struct {
		caseName, source, reason, requester string
		pathForm                            string
		shortensWords                       bool
		shownReason, shownRequester         string
	}{
		{"absent values", filepath.FromSlash("/home/ann/draft.txt"), "", "", wholePath, false, unsetMarker, unsetMarker},
		{"requester of whitespace", filepath.FromSlash("/home/ann/draft.txt"), "remove the draft", "  \t ", wholePath, false, "remove the draft", ""},
		{"tabs and line breaks", filepath.FromSlash("/home/ann/draft.txt"), "first\tsecond\nthird", "agent\talpha\n", wholePath, false, "first second third", "agent alpha"},
		{"spaces in a row", spacedPath, "tidy the folder", "agent alpha", wholePath, false, "tidy the folder", "agent alpha"},
		{"long name under the root", string(filepath.Separator) + longName, "remove the file", "agent alpha", cutName, false, "remove the file", "agent alpha"},
		{"long name in a path of two names", filepath.FromSlash("/tmp/") + longName, "remove the file", "agent alpha", cutName, false, "remove the file", "agent alpha"},
		{"long name in a deep path", filepath.FromSlash("/Users/reader/project files/drafts/") + longName, "remove the file", "agent alpha", cutName, false, "remove the file", "agent alpha"},
		{"several thousand characters", deepDirectory + "source.txt", longWords, longWords, strippedPath, true, "", ""},
		{"wide characters", wideDirectory + "源文件.txt", wideWords, wideWords, strippedPath, true, "", ""},
	} {
		t.Run(listed.caseName, func(t *testing.T) {
			action := store.Action{ID: 31, Type: saferm.Delete, Status: store.Completed, Source: listed.source, Reason: listed.reason, Requester: listed.requester, CreatedAt: time.Now()}

			var listText bytes.Buffer
			if err := render(&listText, false, saferm.List, &saferm.Result{Actions: []store.Action{action}}); err != nil {
				t.Errorf("✗ list text: %v", err)
			}

			listedRows := listRows(t, listText.String())
			if len(listedRows) != 1 {
				t.Fatalf("💣 the list does not hold one row to inspect: %q", listText.String())
			}

			isShownPath := map[string]bool{
				wholePath:    listedRows[0][6] == listed.source,
				strippedPath: isStrippedPath(t, listedRows[0][6], listed.source),
				cutName:      isCutName(t, listedRows[0][6], filepath.Base(listed.source)),
			}
			if !isShownPath[listed.pathForm] {
				t.Errorf("✗ path: got %q, want the %s form of %q", listedRows[0][6], listed.pathForm, listed.source)
			}

			if listed.shortensWords {
				assertShortenedWords(t, listedRows[0][4], listed.requester)
				assertShortenedWords(t, listedRows[0][5], listed.reason)
			} else if listedRows[0][4] != listed.shownRequester || listedRows[0][5] != listed.shownReason {
				t.Errorf("✗ requester and reason: got %q and %q, want %q and %q", listedRows[0][4], listedRows[0][5], listed.shownRequester, listed.shownReason)
			}

			if !t.Failed() {
				t.Log("✓ the action takes one line with each cell under its heading")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ unusual values stay on the line of their action")
	}
}

// TestListFailures verifies invariant #2: List failures.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A list of an action whose type is neither delete nor move returns the
// template error and writes nothing. A list of one delete, and a list without
// actions, written to a stream that refuses every write, each return the
// output error.
func TestListFailures(t *testing.T) {
	deleted := store.Action{ID: 31, Type: saferm.Delete, Status: store.Completed, Source: filepath.FromSlash("/home/ann/draft.txt"), Reason: "remove the draft", CreatedAt: time.Now()}
	untyped := deleted
	untyped.Type = "rename"

	var listText bytes.Buffer
	if err := render(&listText, false, saferm.List, &saferm.Result{Actions: []store.Action{deleted, untyped}}); !errors.Is(err, errs.ErrTemplateRender) || listText.Len() != 0 {
		t.Errorf("✗ list of an action without a known type: %q, %v", listText.String(), err)
	}

	for _, actions := range [][]store.Action{{deleted}, {}} {
		if err := render(refusingWriter{test: t}, false, saferm.List, &saferm.Result{Actions: actions}); !errors.Is(err, errs.ErrOutputWrite) {
			t.Errorf("✗ list of %d actions on a refused stream: %v", len(actions), err)
		}
	}

	if !t.Failed() {
		t.Log("✓ a list that cannot be rendered or written returns its error")
	}
}

// TestListControlCharacters verifies invariant #3: Control characters in paths.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A list of a delete and a move takes the line of headings and one line for
// each action. The delete's name holds a line break, a tab, and a carriage
// return, and its path is shown with the two-character escapes of the three
// in their place. The move's source and destination are each longer than 60
// characters and hold a tab and an escape character, and its paths hold
// neither character and take at most 80 terminal columns.
func TestListControlCharacters(t *testing.T) {
	deleted := store.Action{ID: 31, Type: saferm.Delete, Status: store.Completed, Source: filepath.FromSlash("/home/ann/quarter\nreport\tfinal\r.txt"), Reason: "remove the report", CreatedAt: time.Now()}
	longDirectory := filepath.FromSlash("/home/ann/" + strings.Repeat("reports of the quarter/", 3))
	moved := store.Action{ID: 32, Type: saferm.Move, Status: store.Completed, Source: longDirectory + "first\tdraft.txt", Destination: longDirectory + "second\x1bdraft.txt", Reason: "rename the draft", CreatedAt: time.Now()}

	var listText bytes.Buffer
	if err := render(&listText, false, saferm.List, &saferm.Result{Actions: []store.Action{deleted, moved}}); err != nil {
		t.Errorf("✗ list text: %v", err)
	}

	listedRows := listRows(t, listText.String())
	if len(listedRows) != 2 {
		t.Fatalf("💣 the list does not hold two rows to inspect: %q", listText.String())
	}

	if shownPath := filepath.FromSlash("/home/ann/quarter") + `\nreport\tfinal\r.txt`; listedRows[0][6] != shownPath {
		t.Errorf("✗ a name with control characters: got %q, want %q", listedRows[0][6], shownPath)
	}

	if movedPaths := listedRows[1][6]; strings.ContainsAny(movedPaths, "\t\x1b") || !strings.Contains(movedPaths, `first\tdraft.txt`) || !strings.Contains(movedPaths, `second\x1bdraft.txt`) || runewidth.StringWidth(movedPaths) > 80 {
		t.Errorf("✗ the paths of a move with control characters: %q", movedPaths)
	}

	if !t.Failed() {
		t.Log("✓ control characters in a path are shown as escapes on the line of their action")
	}
}

// FuzzListText checks invariant #4: Arbitrary list values.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// For an arbitrary reason and requester of valid printable text, and two
// paths made of such text as cleaned absolute paths, the text list of a delete
// of the first path and of a move from the first path to the second is the
// line of headings and one line for each action. The delete's path, and each
// of the move's two paths around the catalog arrow, is one of four: the path;
// the path with folders left out of its middle, which is shorter and made of
// a beginning of the path, the ellipsis, and an end of the path that holds
// its entire name; the path's name; or that name with its middle left out,
// which is a beginning of the name, the ellipsis, and an end of the name. The
// reason and the requester under their headings are their text with every
// run of spaces as one space, or a shortened form of that: shorter, and made
// of a beginning of it and the ellipsis. An empty reason or requester shows
// the unset marker. The paths of each action take at most 80 terminal
// columns, and each reason and requester at most 40. Text with a control
// character or a character that is not printable, and a path that is the
// root, holds the ellipsis or the arrow, or ends in a space, are outside this
// check.
func FuzzListText(f *testing.F) {
	f.Add("/Users/reader/a folder with spaces/file name.txt", "/Users/reader/kept/file name.txt", "relocate the quarterly report", "agent one")
	f.Add(strings.Repeat("/界界界界", 40), strings.Repeat("/界界", 10), strings.Repeat("word ", 60), "")
	f.Add(`C:\Users\A Reader\My Documents\notes.txt`, `D:\notes.txt`, strings.Repeat("unbroken", 30), "{{.Path}} $& %d")
	f.Add("", "", "", "")
	f.Add("  leading spaces/and  two spaces", "a", "   ", "  two  spaces  ")
	f.Add(strings.Repeat("a long folder name/", 12)+strings.Repeat("n", 90), "tmp/"+strings.Repeat("m", 90), strings.Repeat("整理 文件 ", 40), strings.Repeat("agent ", 20))
	f.Add("界界界界界界瑌界界界界界界界界界界界界界界界界알界界κ000000界", "界界界界界界瑌界界界界界界界界界界界界界界界界알界界κ000000界", "0", "0")
	f.Add("00000000000000.00000000000000000000", "000000000000000000000", "0", "0")
	f.Add("ڛ", "ߏ", "ᆆᆆᆆ", "0")

	f.Fuzz(func(t *testing.T, source, destination, reason, requester string) {
		source, destination = filepath.Clean(string(filepath.Separator)+source), filepath.Clean(string(filepath.Separator)+destination)
		arrow := " " + appstrings.Text("list.to") + " "

		for _, value := range []string{source, destination, reason, requester} {
			if len(value) > 2048 || !utf8.ValidString(value) {
				return
			}

			for _, character := range value {
				if !unicode.IsPrint(character) {
					return
				}
			}
		}

		for _, path := range []string{source, destination} {
			if strings.Contains(path, appstrings.Text("list.ellipsis")) || strings.Contains(path, arrow) || strings.HasSuffix(path, " ") || path == string(filepath.Separator) {
				return
			}
		}

		deleted := store.Action{ID: 7, Type: saferm.Delete, Status: store.Completed, Source: source, Reason: reason, Requester: requester, CreatedAt: time.Now()}
		moved := store.Action{ID: 8, Type: saferm.Move, Status: store.Completed, Source: source, Destination: destination, Reason: reason, Requester: requester, CreatedAt: time.Now()}

		var listText bytes.Buffer
		if err := render(&listText, false, saferm.List, &saferm.Result{Actions: []store.Action{deleted, moved}}); err != nil {
			t.Errorf("✗ list text: %v", err)
		}

		listedRows := listRows(t, listText.String())
		if len(listedRows) != 2 {
			t.Fatalf("💣 the list does not hold two rows to inspect: %q", listText.String())
		}

		movedSource, movedDestination, hasArrow := strings.Cut(listedRows[1][6], arrow)
		if !hasArrow {
			t.Errorf("✗ the move's paths lack the arrow: %q", listedRows[1][6])
		}

		for _, shown := range []struct{ cell, path string }{{listedRows[0][6], source}, {movedSource, source}, {movedDestination, destination}} {
			if name := filepath.Base(shown.path); shown.cell != shown.path && shown.cell != name && !isStrippedPath(t, shown.cell, shown.path) && !isCutName(t, shown.cell, name) {
				t.Errorf("✗ %q is no form of the path %q", shown.cell, shown.path)
			}
		}

		if runewidth.StringWidth(listedRows[0][6]) > 80 || runewidth.StringWidth(listedRows[1][6]) > 80 {
			t.Errorf("✗ paths wider than 80 columns: %q and %q", listedRows[0][6], listedRows[1][6])
		}

		for _, shown := range []struct{ cell, words string }{{listedRows[0][5], reason}, {listedRows[0][4], requester}, {listedRows[1][5], reason}, {listedRows[1][4], requester}} {
			if runewidth.StringWidth(shown.cell) > 40 {
				t.Errorf("✗ words wider than 40 columns: %q", shown.cell)
			}

			spacedWords := strings.Join(strings.Fields(shown.words), " ")
			if shown.words == "" {
				spacedWords = appstrings.Text("display.unset")
			}

			if shown.cell != spacedWords {
				assertShortenedWords(t, shown.cell, spacedWords)
			}
		}

		if !t.Failed() {
			t.Log("✓ each action takes one line with its values whole or shortened")
		}
	})
}
