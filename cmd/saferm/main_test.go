package main

// Invariants tested:
//  1. CLI configuration: Setup and reset route to configuration with terminal consent, and a declined reset does not finish.
//  2. CLI recovery: Parsed paths and metadata reach recoverable operations and their results.
//  3. CLI maintenance: Decisions, multiple purge IDs, and orphan cleanup reach their operations, and a request saved pending does not finish.
//  4. JSON aliases: Both JSON flag spellings select the same result for every operation.
//  5. CLI move replacement: Both force spellings request recoverable replacement without bypassing review.
//  6. No command: A command line that names no command shows the root help page, whatever the history holds, and an unknown command name fails with that name.
//  7. List limit: The list command shows the newest actions up to the configured limit or the limit given, counts the matches it leaves out, and returns every action as JSON unless a positive limit is given.
//  8. Version forms: The version command and both version switches write the same single line, the command's name followed by a space and the version, without reading settings or opening history. A version switch given with a command is refused before the command runs, except that the command's help option still shows its help page.
//  9. Flag placement: The CLI parses options before, between, and after positional inputs.
//  10. Option scope: Operational options are available only on applicable commands.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	"github.com/urfave/cli/v3"
)

// TestCLIConfiguration verifies invariant #1: CLI configuration.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Setup creates defaults; reset reads scripted consent; refusal preserves bytes
// and returns the unfinished-command error, and affirmation restores defaults.
// Both text and JSON routes report results.
func TestCLIConfiguration(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		home := cliHome(t)
		invokeCLI(t, "", asJSON, "config", "--setup")

		configPath := filepath.Join(home, config.Directory, config.Filename)
		assertCLIFile(t, configPath, config.DefaultDocument)

		altered := "retain-period = 5\n"
		writeCLIFile(t, configPath, altered)
		invokeUnfinished(t, "n\n", asJSON, "config", "--setup", "--reset")
		assertCLIFile(t, configPath, altered)
		invokeCLI(t, "\n", asJSON, "config", "--setup", "--reset")
		assertCLIFile(t, configPath, config.DefaultDocument)
		invokeCLI(t, "", asJSON, "config")
	}

	if !t.Failed() {
		t.Log("✓ CLI configuration follows consent")
	}
}

// TestCLIRecovery verifies invariant #2: CLI recovery.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Delete records metadata, list filters select it, view preserves its source,
// restore returns its contents, and a forced move restoration replaces the
// occupant recoverably.
// Every operational result is rendered in the selected text or JSON format,
// including source paths containing characters that JSON must escape. The text
// list is checked for the name of the deleted file.
func TestCLIRecovery(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		home := configuredCLIHome(t)
		source := filepath.Join(home, "source & review")
		writeCLIFile(t, source, "payload")
		invokeCLI(t, "", asJSON, "delete", source, "reason", "--requester", "agent", "--description", "details")

		action := latestCLIAction(t)
		if action.Source != source || action.Requester != "agent" || action.Description != "details" || action.Reason != "reason" {
			t.Errorf("✗ CLI deletion metadata: %+v", action)
		}

		assertCLIFile(t, filepath.Join(home, "trash", action.TrashID), "payload")

		if _, err := os.Lstat(source); !os.IsNotExist(err) {
			t.Errorf("✗ deleted source remains: %v", err)
		}

		listed := invokeCLI(t, "", asJSON, "list", "--type", "delete", "--status", appstrings.Text("status.1"))
		if asJSON {
			var listedActions []store.Action
			if err := json.Unmarshal([]byte(listed), &listedActions); err != nil || len(listedActions) != 1 || listedActions[0].ID != action.ID || listedActions[0].Source != source {
				t.Errorf("✗ list did not preserve the selected action: %s, %v", listed, err)
			}
		} else if !strings.Contains(listed, filepath.Base(source)) {
			t.Error("✗ list omitted selected action")
		}

		id := strconv.FormatInt(action.ID, 10)

		viewed := invokeCLI(t, "", asJSON, "view", id)
		if asJSON {
			var viewedAction store.Action
			if err := json.Unmarshal([]byte(viewed), &viewedAction); err != nil || viewedAction.ID != action.ID || viewedAction.Source != source {
				t.Errorf("✗ view did not preserve the selected action: %s, %v", viewed, err)
			}
		} else if !strings.Contains(viewed, source) {
			t.Error("✗ view omitted source")
		}

		invokeCLI(t, "", asJSON, "restore", id)
		assertCLIFile(t, source, "payload")

		destination := filepath.Join(home, "destination")
		invokeCLI(t, "", asJSON, "move", source, destination, "relocate")

		action = latestCLIAction(t)
		if action.Destination != destination {
			t.Errorf("✗ CLI move destination: %+v", action)
		}

		assertCLIFile(t, destination, "payload")
		writeCLIFile(t, source, "occupant")
		restoreOutput := invokeCLI(t, "", asJSON, "restore", strconv.FormatInt(action.ID, 10), "--force")

		occupyingDelete := latestCLIAction(t)
		if occupyingDelete.ID == action.ID || occupyingDelete.Type != saferm.Delete || occupyingDelete.Status != store.Completed {
			t.Errorf("✗ CLI restore omitted occupying delete: %+v", occupyingDelete)
		}

		assertCLIFile(t, filepath.Join(home, "trash", occupyingDelete.TrashID), "occupant")

		if asJSON {
			var restoredResult saferm.Result
			if err := json.Unmarshal([]byte(restoreOutput), &restoredResult); err != nil || len(restoredResult.Actions) != 2 || restoredResult.Actions[0].ID != occupyingDelete.ID || restoredResult.Actions[1].ID != action.ID {
				t.Errorf("✗ CLI restore lost action order: %q, %v", restoreOutput, err)
			}
		}

		assertCLIFile(t, source, "payload")
	}

	if !t.Failed() {
		t.Log("✓ CLI recovery routes arguments and flags")
	}
}

// TestCLIMaintenance verifies invariant #3: CLI maintenance.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// A protected delete is saved pending and returns the unfinished-command
// error. Dispose approves it, purge receives multiple IDs, and cleanup removes
// eligible and orphaned records without deleting restored source files.
func TestCLIMaintenance(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		home := configuredCLIHome(t)
		protected := filepath.Join(home, "protected")
		writeCLIFile(t, protected, "reviewed")
		invokeUnfinished(t, "", asJSON, "delete", protected, "review")

		action := latestCLIAction(t)
		if action.Status != store.Pending {
			t.Errorf("✗ review not pending: %+v", action)
		}

		assertCLIFile(t, protected, "reviewed")

		firstID := strconv.FormatInt(action.ID, 10)
		invokeCLI(t, "", asJSON, "dispose", firstID, "approve")

		second := filepath.Join(home, "second")
		writeCLIFile(t, second, "second payload")
		invokeCLI(t, "", asJSON, "delete", second, "remove")
		secondAction := latestCLIAction(t)
		invokeCLI(t, "", asJSON, "purge", firstID, strconv.FormatInt(secondAction.ID, 10))

		actions, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
		if err != nil || len(actions.Actions) != 2 {
			t.Errorf("✗ purge records: %+v, %v", actions, err)
		}

		for _, record := range actions.Actions {
			if record.Status != store.Purged {
				t.Errorf("✗ batch ID not purged: %+v", record)
			}

			if _, err := os.Lstat(filepath.Join(home, "trash", record.TrashID)); !os.IsNotExist(err) {
				t.Errorf("✗ purge left item: %v", err)
			}
		}

		missing := filepath.Join(home, "missing")
		writeCLIFile(t, missing, "orphan")
		invokeCLI(t, "", asJSON, "delete", missing, "remove")
		orphan := latestCLIAction(t)

		recovered := filepath.Join(home, "manual recovery")
		if err := os.Rename(filepath.Join(home, "trash", orphan.TrashID), recovered); err != nil {
			t.Fatalf("💣 manual recovery fixture: %v", err)
		}

		invokeCLI(t, "", asJSON, "cleanup", "--orphans")

		actions, err = saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
		if err != nil || len(actions.Actions) != 0 {
			t.Errorf("✗ cleanup did not remove eligible records: %+v, %v", actions, err)
		}

		assertCLIFile(t, recovered, "orphan")
	}

	if !t.Failed() {
		t.Log("✓ CLI decisions and maintenance route all inputs")
	}
}

// TestJSONAliases verifies invariant #4: JSON aliases.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Every operational command returns identical JSON with either flag spelling,
// after the command name. Missing inputs also produce JSON diagnostics.
func TestJSONAliases(t *testing.T) {
	cliHome(t)

	for _, operation := range newCommand().Commands {
		if operation.Name == commandHelp {
			continue
		}

		var referenceJSON string

		for _, jsonFlag := range []string{"-j", "--json"} {
			arguments := []string{"saferm", operation.Name, jsonFlag}
			command := newCommand()

			var standardOutput, diagnostics bytes.Buffer

			command.Writer, command.ErrWriter = &standardOutput, &diagnostics
			commandErr := execute(t.Context(), command, arguments)

			renderedJSON := standardOutput.String()
			if commandErr != nil {
				renderedJSON = diagnostics.String()
			}

			if !json.Valid([]byte(renderedJSON)) {
				t.Errorf("✗ %v did not return JSON: %q, %v", arguments, renderedJSON, commandErr)
			}

			if referenceJSON == "" {
				referenceJSON = renderedJSON
			} else if renderedJSON != referenceJSON {
				t.Errorf("✗ JSON aliases differ for %s", operation.Name)
			}
		}
	}

	if !t.Failed() {
		t.Log("✓ JSON aliases agree for every operation")
	}
}

// TestCLIMoveReplacement verifies invariant #5: CLI move replacement.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// --force and -f work with move's metadata flags on either side of positional
// inputs. They skip the replacement question but leave both actions pending
// when the occupying destination requires review, which the command reports
// as unfinished. Approving its delete completes the move and preserves the
// occupant in trash.
func TestCLIMoveReplacement(t *testing.T) {
	for _, forceFlag := range []string{"--force", "-f"} {
		t.Run(forceFlag, func(t *testing.T) {
			home := configuredCLIHome(t)
			source, destination := filepath.Join(home, "source"), filepath.Join(home, "protected")
			writeCLIFile(t, source, "moving contents")
			writeCLIFile(t, destination, "occupying contents")

			arguments := []string{"move", forceFlag, source, destination, "replace", "--requester", "Agent"}
			if forceFlag == "-f" {
				arguments = []string{"move", source, "--requester", "Agent", destination, "replace", forceFlag}
			}

			output := invokeUnfinished(t, "", true, arguments...)

			var pair saferm.Result
			if err := json.Unmarshal([]byte(output), &pair); err != nil || len(pair.Actions) != 2 {
				t.Errorf("✗ move flags did not return a linked pair: %q, %v", output, err)

				return
			}

			moved, deleted := pair.Actions[0], pair.Actions[1]
			if moved.Type != saferm.Move || deleted.Type != saferm.Delete || moved.Status != store.Pending || deleted.Status != store.Pending || moved.ID >= deleted.ID || moved.BlockerID != deleted.ID || moved.Requester != "Agent" || deleted.Requester != "Agent" {
				t.Errorf("✗ force bypassed review or lost metadata: %+v", pair)
			}

			assertCLIFile(t, source, "moving contents")
			assertCLIFile(t, destination, "occupying contents")
			output = invokeCLI(t, "", true, "dispose", strconv.FormatInt(deleted.ID, 10), "approve")

			var approved saferm.Result
			if err := json.Unmarshal([]byte(output), &approved); err != nil || len(approved.Actions) != 2 {
				t.Errorf("✗ linked approval results missing: %q, %v", output, err)
			} else {
				for _, action := range approved.Actions {
					if action.Status != store.Completed {
						t.Errorf("✗ approval did not finish action: %+v", action)
					}
				}
			}

			assertCLIFile(t, destination, "moving contents")
			assertCLIFile(t, filepath.Join(home, "trash", deleted.TrashID), "occupying contents")

			if _, err := os.Lstat(source); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("✗ source remains after approved move: %v", err)
			}

			if !t.Failed() {
				t.Log("✓ move replacement flags preserve independent review")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ both force spellings reach recoverable move replacement")
	}
}

// TestNoCommand verifies invariant #6: No command.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// With an empty history and again with a recorded delete and move, the command
// line with no command writes exactly the page that the help command writes,
// and both return no error. An unknown command name, alone and as a help
// topic, returns the unknown-command error, writes the quoted name with the
// catalog cause to the error stream, and writes nothing to the output.
func TestNoCommand(t *testing.T) {
	home := configuredCLIHome(t)

	for range 2 {
		if shownPage, helpPage := invokeCLI(t, "", false), invokeCLI(t, "", false, "help"); shownPage != helpPage {
			t.Errorf("✗ no command and help differ: %q, %q", shownPage, helpPage)
		}

		source := filepath.Join(home, "listed source")
		writeCLIFile(t, source, "payload")
		invokeCLI(t, "", false, "move", source, filepath.Join(home, "listed destination"), "relocate")
		invokeCLI(t, "", false, "delete", filepath.Join(home, "listed destination"), "remove")
	}

	for _, arguments := range [][]string{{"saferm", "show"}, {"saferm", "help", "show"}} {
		command := newCommand()

		var standardOutput, diagnostics bytes.Buffer

		command.Writer, command.ErrWriter = &standardOutput, &diagnostics
		if err := execute(t.Context(), command, arguments); !errors.Is(err, errs.ErrCommandUnknown) {
			t.Errorf("✗ unknown command %v: %v", arguments, err)
		}

		if unknownText := strconv.Quote("show") + ": " + appstrings.Text("error.commandUnknown") + "\n"; standardOutput.Len() != 0 || diagnostics.String() != unknownText {
			t.Errorf("✗ unknown command output for %v: %q, %q", arguments, standardOutput.String(), diagnostics.String())
		}
	}

	if !t.Failed() {
		t.Log("✓ no command shows the help page, and an unknown command is named")
	}
}

// TestListLimit verifies invariant #7: List limit.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// Of three completed deletes, text shows the newest matches up to the configured or
// explicit limit. It reports the number shown and total only when matches are
// omitted. Zero includes all three. Decimal limits allow leading zeroes. JSON returns
// all three oldest first by default or at zero. A positive limit returns the newest
// first regardless of JSON flag placement. Missing, empty, negative, fractional,
// hexadecimal, overflowing, and nonnumeric limits return ErrInputInvalid, write a
// diagnostic, and produce no result. For a negative limit either JSON flag position
// produces JSON diagnostics. For an unparseable value only a preceding JSON flag
// does.
func TestListLimit(t *testing.T) {
	home := configuredCLIHome(t)
	configPath := filepath.Join(home, config.Directory, config.Filename)
	writeCLIFile(t, configPath, fmt.Sprintf("trash-path = %q\nlist-limit = 1\n", filepath.ToSlash(filepath.Join(home, "trash"))))

	names := []string{"oldest", "middle", "newest"}
	sources, actionIDs := make([]string, 0, len(names)), make([]int64, 0, len(names))

	for _, name := range names {
		source := filepath.Join(home, name+" file")
		writeCLIFile(t, source, "payload")
		invokeCLI(t, "", true, "delete", source, "remove")

		sources, actionIDs = append(sources, source), append(actionIDs, latestCLIAction(t).ID)
	}

	for _, textCase := range []struct {
		arguments  []string
		shownCount int
	}{
		{[]string{"list"}, 1},
		{[]string{"list", "--limit", "2"}, 2},
		{[]string{"list", "--limit", "002"}, 2},
		{[]string{"list", "--limit=3"}, 3},
		{[]string{"list", "--limit", "0", "--type", "delete"}, 3},
	} {
		listText := invokeCLI(t, "", false, textCase.arguments...)

		for sourceIndex, source := range sources {
			if isShown := sourceIndex >= len(sources)-textCase.shownCount; strings.Contains(listText, filepath.Base(source)) != isShown {
				t.Errorf("✗ %v shows %q: %t", textCase.arguments, source, !isShown)
			}
		}

		if countText := fmt.Sprintf(appstrings.Text("list.omitted"), textCase.shownCount, len(sources)); strings.Contains(listText, countText) != (textCase.shownCount < len(sources)) {
			t.Errorf("✗ %v count of omitted actions: %q", textCase.arguments, listText)
		}
	}

	for _, jsonCase := range []struct {
		arguments []string
		listedIDs []int64
	}{
		{[]string{"list"}, actionIDs},
		{[]string{"list", "--limit", "0"}, actionIDs},
		{[]string{"list", "--limit", "2"}, []int64{actionIDs[2], actionIDs[1]}},
		{[]string{"list", "--json", "--limit", "2"}, []int64{actionIDs[2], actionIDs[1]}},
	} {
		var listedActions []store.Action
		if err := json.Unmarshal([]byte(invokeCLI(t, "", true, jsonCase.arguments...)), &listedActions); err != nil {
			t.Errorf("✗ %v JSON: %v", jsonCase.arguments, err)
		}

		listedIDs := make([]int64, 0, len(listedActions))
		for _, action := range listedActions {
			listedIDs = append(listedIDs, action.ID)
		}

		if !slices.Equal(listedIDs, jsonCase.listedIDs) {
			t.Errorf("✗ %v listed IDs: got %v, want %v", jsonCase.arguments, listedIDs, jsonCase.listedIDs)
		}
	}

	for _, invalidCase := range []struct {
		arguments []string
		isJSON    bool
	}{
		{[]string{"saferm", "list", "--limit", "many"}, false},
		{[]string{"saferm", "list", "--limit", "-1"}, false},
		{[]string{"saferm", "list", "--limit=-1"}, false},
		{[]string{"saferm", "list", "--limit", "1.5"}, false},
		{[]string{"saferm", "list", "--limit", "0x10"}, false},
		{[]string{"saferm", "list", "--limit", "99999999999999999999"}, false},
		{[]string{"saferm", "list", "--limit", ""}, false},
		{[]string{"saferm", "list", "--limit"}, false},
		{[]string{"saferm", "list", "--json", "--limit", "many"}, true},
		{[]string{"saferm", "list", "--limit", "many", "--json"}, false},
		{[]string{"saferm", "list", "--json", "--limit", "-1"}, true},
		{[]string{"saferm", "list", "--limit", "-1", "-j"}, true},
	} {
		command := newCommand()

		var standardOutput, diagnostics bytes.Buffer

		command.Writer, command.ErrWriter = &standardOutput, &diagnostics
		if err := execute(t.Context(), command, invalidCase.arguments); !errors.Is(err, errs.ErrInputInvalid) || standardOutput.Len() != 0 || diagnostics.Len() == 0 {
			t.Errorf("✗ limit of %v: %v, %q, %q", invalidCase.arguments, err, standardOutput.String(), diagnostics.String())
		}

		if json.Valid(diagnostics.Bytes()) != invalidCase.isJSON {
			t.Errorf("✗ diagnostic format of %v: %q", invalidCase.arguments, diagnostics.String())
		}
	}

	if !t.Failed() {
		t.Log("✓ the list limit selects the newest actions and counts the rest")
	}
}

// TestVersionForms verifies invariant #8: Version forms.
// Test class: Core.
// Test kind: Permanent.
// What is under test:
// The version command and both root version switches produce the same single line
// even with malformed settings. That line is saferm, a space, and the version that
// JSON version output contains, which is not empty. Each root switch with config
// --setup --reset returns ErrInputInvalid, writes a diagnostic, and produces no
// result. With config --help it prints config help. The configuration remains the
// only file in the SafeRM directory and its contents stay intact.
func TestVersionForms(t *testing.T) {
	home := cliHome(t)
	configPath := filepath.Join(home, config.Directory, config.Filename)

	if err := os.Mkdir(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatalf("💣 fixture directory: %v", err)
	}

	writeCLIFile(t, configPath, "invalid = [")

	versionLine := invokeCLI(t, "", false, "version")
	if strings.Count(versionLine, "\n") != 1 || !strings.HasSuffix(versionLine, "\n") || strings.TrimSpace(versionLine) == "" {
		t.Errorf("✗ version line: %q", versionLine)
	}

	for _, versionSwitch := range []string{"--version", "-v"} {
		if switchLine := invokeCLI(t, "", false, versionSwitch); switchLine != versionLine {
			t.Errorf("✗ %s differs from the version command: %q, %q", versionSwitch, switchLine, versionLine)
		}
	}

	var versionJSON struct {
		Version string `json:"version"`
	}

	if err := json.Unmarshal([]byte(invokeCLI(t, "", true, "version")), &versionJSON); err != nil || versionJSON.Version == "" || "saferm "+versionJSON.Version+"\n" != versionLine {
		t.Errorf("✗ version JSON and version line: %+v, %v, %q", versionJSON, err, versionLine)
	}

	for _, versionSwitch := range []string{"--version", "-v"} {
		command := newCommand()

		var standardOutput, diagnostics bytes.Buffer

		command.Writer, command.ErrWriter = &standardOutput, &diagnostics
		if err := execute(t.Context(), command, []string{"saferm", versionSwitch, "config", "--setup", "--reset"}); !errors.Is(err, errs.ErrInputInvalid) || standardOutput.Len() != 0 || diagnostics.Len() == 0 {
			t.Errorf("✗ %s with a command: %v, %q, %q", versionSwitch, err, standardOutput.String(), diagnostics.String())
		}
	}

	configHelp := invokeCLI(t, "", false, "help", "config")

	for _, versionSwitch := range []string{"--version", "-v"} {
		if shownHelp := invokeCLI(t, "", false, versionSwitch, "config", "--help"); shownHelp != configHelp || configHelp == "" {
			t.Errorf("✗ %s with a command's help option: %q", versionSwitch, shownHelp)
		}
	}

	assertCLIFile(t, configPath, "invalid = [")

	if directoryEntries, err := os.ReadDir(filepath.Dir(configPath)); err != nil || len(directoryEntries) != 1 {
		t.Errorf("✗ version created files: %v, %v", directoryEntries, err)
	}

	if !t.Failed() {
		t.Log("✓ the three version forms agree and touch neither settings nor history")
	}
}

// TestFlagPlacement verifies invariant #9: Flag placement.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A delete with the options before, between, or after its positional arguments parses
// the same source, reason, requester, and JSON flag.
func TestFlagPlacement(t *testing.T) {
	for _, arguments := range [][]string{
		{"saferm", "delete", "--json", "--requester", "agent", "source", "reason"},
		{"saferm", "delete", "--requester", "agent", "source", "--json", "reason"},
		{"saferm", "delete", "source", "--requester", "agent", "reason", "-j"},
		{"saferm", "delete", "source", "reason", "--requester", "agent", "--json"},
	} {
		command := newCommand()

		deleteCommand := command.Command("delete")
		if deleteCommand == nil {
			t.Error("✗ delete command unavailable")

			continue
		}

		deleteCommand.Action = inspectParsedDelete
		deleteCommand.Metadata = map[string]any{"test": t}
		command.Writer = &bytes.Buffer{}

		command.ErrWriter = &bytes.Buffer{}
		if err := command.Run(t.Context(), arguments); err != nil {
			t.Errorf("✗ parsing %v: %v", arguments, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ flag placement")
	}
}

// TestOptionScope verifies invariant #10: Option scope.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Root and help reject both JSON flag spellings, including JSON before an
// operational command name, and the root rejects the list limit. Commands
// also reject other inapplicable options.
func TestOptionScope(t *testing.T) {
	cliHome(t)

	for _, arguments := range [][]string{
		{"saferm", "--force", "move"},
		{"saferm", "-f", "move"},
		{"saferm", "--limit", "3"},
		{"saferm", "list", "--version"},
		{"saferm", "list", "-v"},
		{"saferm", "delete", "--limit", "3"},
		{"saferm", "help", "move", "--force"},
		{"saferm", "delete", "--force"},
		{"saferm", "dispose", "--force"},
		{"saferm", "view", "-f"},
		{"saferm", "list", "--force"},
		{"saferm", "config", "--requester", "agent"},
		{"saferm", "-j"},
		{"saferm", "--json"},
		{"saferm", "-j", "config"},
		{"saferm", "--json", "config"},
		{"saferm", "help", "-j"},
		{"saferm", "help", "--json"},
		{"saferm", "help", "config", "-j"},
		{"saferm", "help", "config", "--json"},
	} {
		command := newCommand()
		command.Writer = &bytes.Buffer{}

		command.ErrWriter = &bytes.Buffer{}
		if err := command.Run(t.Context(), arguments); !errors.Is(err, errs.ErrInputInvalid) {
			t.Errorf("✗ invalid option accepted: %v", arguments)
		}
	}

	if !t.Failed() {
		t.Log("✓ command option scope")
	}
}

// inspectParsedDelete reports a test failure if the delete command lost its source,
// reason, requester, or JSON flag. It returns nil to the command runner.
func inspectParsedDelete(_ context.Context, command *cli.Command) error {
	command.Metadata["test"].(*testing.T).Helper()
	t := command.Metadata["test"].(*testing.T)

	if command.StringArg("source") != "source" || command.StringArg("reason") != "reason" || command.String("requester") != "agent" || !command.Bool("json") {
		t.Errorf("✗ parsed input differs: %v", command)
	}

	return nil
}

// cliHome sets the test’s home directory to a temporary directory and returns its
// resolved path.
// Test class: Core: Helper.
func cliHome(t *testing.T) string {
	t.Helper()

	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	return home
}

// configuredCLIHome creates a temporary test home with a trash directory setting, zero
// retention, and a review rule for protected files. It returns the home path.
// Test class: Core: Helper.
func configuredCLIHome(t *testing.T) string {
	t.Helper()
	home := cliHome(t)

	configPath := filepath.Join(home, config.Directory, config.Filename)
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatalf("💣 fixture config directory: %v", err)
	}

	writeCLIFile(t, configPath, fmt.Sprintf("trash-path = %q\nretain-period = 0\nrequire-review = [\"**/protected\"]\n", filepath.ToSlash(filepath.Join(home, "trash"))))

	return home
}

// invokeCLI runs the supplied command arguments with scripted input and returns
// standard output. It reports a test failure on a command error, empty output, or
// invalid JSON when JSON was requested.
// Test class: Core: Helper.
func invokeCLI(t *testing.T, input string, asJSON bool, arguments ...string) string {
	t.Helper()

	command := newCommand()

	var output, diagnostics bytes.Buffer

	command.Reader = strings.NewReader(input)
	command.Writer = &output
	command.ErrWriter = &diagnostics
	commandLine := []string{"saferm"}

	commandLine = append(commandLine, arguments...)
	if asJSON {
		commandLine = append(commandLine, "--json")
	}

	if err := execute(t.Context(), command, commandLine); err != nil {
		t.Errorf("✗ CLI %v: %v; %s", arguments, err, diagnostics.String())
	}

	if asJSON && !json.Valid(output.Bytes()) {
		t.Errorf("✗ invalid JSON for %v: %s", arguments, output.String())
	}

	if output.Len() == 0 {
		t.Errorf("✗ empty output for %v", arguments)
	}

	return output.String()
}

// invokeUnfinished runs the supplied command arguments with scripted input and returns
// standard output. It checks for ErrCommandUnfinished, a nonempty result in the
// requested format, and no duplicate diagnostic for that error.
// Test class: Core: Helper.
func invokeUnfinished(t *testing.T, input string, asJSON bool, arguments ...string) string {
	t.Helper()

	command := newCommand()

	var output, diagnostics bytes.Buffer

	command.Reader = strings.NewReader(input)
	command.Writer = &output
	command.ErrWriter = &diagnostics

	commandLine := append([]string{"saferm"}, arguments...)

	if asJSON {
		commandLine = append(commandLine, "--json")
	}

	if err := execute(t.Context(), command, commandLine); !errors.Is(err, errs.ErrCommandUnfinished) {
		t.Errorf("✗ CLI %v did not report an unfinished command: %v; %s", arguments, err, diagnostics.String())
	}

	if strings.Contains(diagnostics.String(), errs.ErrCommandUnfinished.Error()) {
		t.Errorf("✗ CLI %v wrote a second diagnostic: %s", arguments, diagnostics.String())
	}

	if output.Len() == 0 || (asJSON && !json.Valid(output.Bytes())) {
		t.Errorf("✗ CLI %v result: %s", arguments, output.String())
	}

	return output.String()
}

// writeCLIFile writes the given contents to the test path and stops the test on
// failure.
// Test class: Core: Helper.
func writeCLIFile(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("💣 fixture file: %v", err)
	}
}

// assertCLIFile checks that the file at the given path contains exactly the supplied
// text.
// Test class: Core: Helper.
func assertCLIFile(t *testing.T, path, contents string) {
	t.Helper()

	actual, err := os.ReadFile(path)
	if err != nil || string(actual) != contents {
		t.Errorf("✗ file %q: %q, %v", path, actual, err)
	}
}

// latestCLIAction returns the most recently recorded action. If listing fails or
// history is empty, it reports a test failure and returns an empty action.
// Test class: Core: Helper.
func latestCLIAction(t *testing.T) store.Action {
	t.Helper()

	result, err := saferm.Run(t.Context(), &saferm.Request{Command: saferm.List})
	if err != nil || len(result.Actions) == 0 {
		t.Errorf("✗ inspect created action: %v", err)

		return store.Action{}
	}

	return result.Actions[len(result.Actions)-1]
}
