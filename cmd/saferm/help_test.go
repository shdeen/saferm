package main

// Invariants tested:
//  1. Help routing: All conventional help forms select the same page without operational setup.
//  2. Help option scope: Each page lists only its applicable options.
//  3. Help with arguments: Help flags select the command page even after its arguments.
//  4. Help page content: A help page holds the command line and its options, and no text after the options.
//  5. Option forms: A page shows its command's arguments and options in the usage line, a name for the value of each option that takes one, and the values that the option accepts.

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/store"
)

// TestHelpRouting verifies invariant #1: Help routing.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Root and every command return matching pages for help, -h, and --help;
// adding JSON leaves help as text. No home directory is needed for help.
func TestHelpRouting(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	for _, name := range []string{"", "delete", "move", "list", "view", "dispose", "restore", "purge", "cleanup", "config", "version"} {
		arguments := []string{"saferm", "help"}
		if name != "" {
			arguments = append(arguments, name)
		}

		reference := renderTestHelp(t, arguments)
		if reference == "" {
			t.Errorf("✗ no help for %q", name)
		}

		for _, flag := range []string{"-h", "--help"} {
			arguments = []string{"saferm"}
			if name != "" {
				arguments = append(arguments, name, "--json")
			}

			arguments = append(arguments, flag)
			if rendered := renderTestHelp(t, arguments); rendered != reference {
				t.Errorf("✗ inconsistent help for %q with %s", name, flag)
			}
		}
	}

	if !t.Failed() {
		t.Log("✓ conventional help routing")
	}
}

// TestHelpOptions verifies invariant #2: Help option scope.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Root help omits operational options; restore and move include force and
// JSON, and list includes its limit. The list page holds one line for the
// limit, and that line holds the option and exactly the maintained text of the
// limit. One of the whole numbers in that text is the built-in list limit that
// the embedded configuration sets. Expected option texts are read from the
// maintained help templates.
func TestHelpOptions(t *testing.T) {
	root := renderTestHelp(t, []string{"saferm", "help"})

	restore := renderTestHelp(t, []string{"saferm", "help", "restore"})
	if strings.Contains(root, helpText("flag.force")) || strings.Contains(root, helpText("flag.limit")) {
		t.Error("✗ root shows an option of another command")
	}

	if !strings.Contains(root, helpText("flag.version")) || !strings.Contains(root, helpText("version.usage")) || strings.Contains(restore, helpText("flag.version")) {
		t.Error("✗ the version switch and command belong to the root page alone")
	}

	if strings.Contains(root, helpText("flag.json")) || strings.Contains(renderTestHelp(t, []string{"saferm", "help", "help"}), helpText("flag.json")) {
		t.Error("✗ help advertises JSON where only help text is produced")
	}

	if !strings.Contains(restore, helpText("flag.json")) || !strings.Contains(restore, helpText("flag.force")) {
		t.Error("✗ restore lacks applicable options")
	}

	if move := renderTestHelp(t, []string{"saferm", "help", "move"}); !strings.Contains(move, helpText("flag.force")) || strings.Contains(move, helpText("flag.limit")) {
		t.Error("✗ move options are not its own")
	}

	list := renderTestHelp(t, []string{"saferm", "help", "list"})
	if strings.Contains(list, helpText("flag.force")) {
		t.Error("✗ list options are not its own")
	}

	embedded, err := config.Decode(config.DefaultDocument)
	if err != nil || embedded.ListLimit == nil {
		t.Fatalf("💣 embedded list limit: %v", err)
	}

	limitText, limitLines := strings.ReplaceAll(helpText("flag.limit"), "`", ""), 0

	for listLine := range strings.SplitSeq(list, "\n") {
		if shownText, isLimit := strings.CutPrefix(strings.TrimSpace(listLine), "--limit <count>"); isLimit {
			limitLines++

			if strings.TrimSpace(shownText) != limitText {
				t.Errorf("✗ the limit's line holds other than its maintained text: %q", listLine)
			}
		}
	}

	if limitLines != 1 || !slices.Contains(regexp.MustCompile(`[0-9]+`).FindAllString(limitText, -1), strconv.Itoa(*embedded.ListLimit)) {
		t.Errorf("✗ list help has %d lines for its limit, or its text does not name the built-in limit of %d: %q", limitLines, *embedded.ListLimit, limitText)
	}

	if !t.Failed() {
		t.Log("✓ help option scope")
	}
}

// TestHelpAfterArguments verifies invariant #3: Help with arguments.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// A help flag after source and reason arguments displays delete help without
// trying to inspect either supplied path or operational configuration. Either
// JSON alias preserves the same plain-text help.
func TestHelpAfterArguments(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	reference := renderTestHelp(t, []string{"saferm", "help", "delete"})

	for _, flag := range []string{"-h", "--help"} {
		for _, jsonFlag := range []string{"", "-j", "--json"} {
			arguments := []string{"saferm", "delete", "source", "reason", flag}
			if jsonFlag != "" {
				arguments = append(arguments, jsonFlag)
			}

			if rendered := renderTestHelp(t, arguments); rendered != reference {
				t.Errorf("✗ help after arguments: %v", arguments)
			}
		}
	}

	if !t.Failed() {
		t.Log("✓ help ignores operation arguments")
	}
}

// TestHelpPageContent verifies invariant #4: Help page content.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// The root page and the page of every command end with a line of the options
// list, so no text follows the options.
func TestHelpPageContent(t *testing.T) {
	for _, name := range []string{"", "delete", "move", "list", "view", "dispose", "restore", "purge", "cleanup", "config", "version", "help"} {
		arguments := []string{"saferm", "help"}
		if name != "" {
			arguments = append(arguments, name)
		}

		pageLines := strings.Split(strings.TrimRight(renderTestHelp(t, arguments), "\n"), "\n")
		if lastLine := pageLines[len(pageLines)-1]; !strings.HasPrefix(strings.TrimLeft(lastLine, " "), "-") {
			t.Errorf("✗ help for %q has text after its options: %q", name, lastLine)
		}
	}

	if !t.Failed() {
		t.Log("✓ help pages end with their options")
	}
}

// TestHelpOptionForms verifies invariant #5: Option forms.
// Test class: Core: Incidental.
// Test kind: Permanent.
// What is under test:
// List help includes the usage with both filters and the count limit, both action
// types, and every status name. Help for delete, move, list, restore, cleanup, and
// config omits generic value placeholders.
func TestHelpOptionForms(t *testing.T) {
	listPage := renderTestHelp(t, []string{"saferm", "help", "list"})
	shownTexts := []string{
		"Usage: saferm list [--type <type>] [--status <status>] [--limit <count>]\n",
		"--type <type>",
		"--status <status>",
		"--limit <count>",
		"delete or move",
	}

	for status := store.Completed; status <= store.Failed; status++ {
		shownTexts = append(shownTexts, appstrings.Text("status."+strconv.Itoa(status)))
	}

	for _, shownText := range shownTexts {
		if !strings.Contains(listPage, shownText) {
			t.Errorf("✗ list help lacks %q", shownText)
		}
	}

	for _, name := range []string{"delete", "move", "list", "restore", "cleanup", "config"} {
		commandPage := renderTestHelp(t, []string{"saferm", "help", name})
		if strings.Contains(commandPage, " value") || strings.Contains(commandPage, "VALUE") || strings.Contains(commandPage, " string") {
			t.Errorf("✗ %s help names a value generically: %q", name, commandPage)
		}
	}

	if !t.Failed() {
		t.Log("✓ help names each value and lists what it accepts")
	}
}

// renderTestHelp runs the supplied help arguments and returns the combined output and
// diagnostic text. It marks the test failed if the command returns an error.
// Test class: Core: Helper.
func renderTestHelp(t *testing.T, arguments []string) string {
	t.Helper()

	command := newCommand()

	var buffer bytes.Buffer

	command.Writer = &buffer

	command.ErrWriter = &buffer
	if err := command.Run(t.Context(), arguments); err != nil {
		t.Errorf("✗ help %v: %v", arguments, err)
	}

	return buffer.String()
}
