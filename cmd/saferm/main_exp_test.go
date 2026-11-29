package main

// Invariants tested:
//  1. CLI failures: Invalid operational input produces identifiable errors in the selected format.
//  2. CLI option failures: Inapplicable flags fail in the format selected by the invoked command.
//  3. Misnamed commands: A first argument that is no command is refused by name and produces no result, whatever it holds.
//  4. No command without setup: A command line that names no command shows the root help page without reading settings or opening history.
//  5. Literal paths: A diagnostic names a path that holds spaces and backslashes once, with the path's own characters, in text and in decoded JSON.

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
)

// TestCLIFailures verifies invariant #1: CLI failures.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// An invalid action ID reaches shared validation and produces no success output.
// Diagnostics contain catalog copy in text mode and valid JSON in JSON mode.
func TestCLIFailures(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		cliHome(t)

		command := newCommand()

		var output, diagnostics bytes.Buffer

		command.Writer = &output
		command.ErrWriter = &diagnostics

		arguments := []string{"saferm", "view", "invalid"}
		if asJSON {
			arguments = append(arguments, "--json")
		}

		if err := execute(t.Context(), command, arguments); !errors.Is(err, errs.ErrInputInvalid) {
			t.Errorf("✗ operational input error: %v", err)
		}

		if output.Len() != 0 {
			t.Error("✗ failure emitted success output")
		}

		if asJSON {
			if !json.Valid(diagnostics.Bytes()) {
				t.Errorf("✗ diagnostic JSON: %s", diagnostics.String())
			}
		} else if !strings.Contains(diagnostics.String(), appstrings.Text("error.inputInvalid")) {
			t.Error("✗ diagnostic omitted input error")
		}
	}

	if !t.Failed() {
		t.Log("✓ CLI failures honor output format")
	}
}

// TestCLIOptionFailures verifies invariant #2: CLI option failures.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Root and help reject JSON flags with plain-text diagnostics. An operational
// command with either JSON alias returns JSON for a subsequent unknown flag.
// All rejected invocations return the input-error sentinel and no success output.
func TestCLIOptionFailures(t *testing.T) {
	cliHome(t)

	for _, jsonFlag := range []string{"-j", "--json"} {
		for _, failureCase := range []struct {
			arguments []string
			jsonError bool
		}{
			{arguments: []string{"saferm", jsonFlag}},
			{arguments: []string{"saferm", jsonFlag, "config"}},
			{arguments: []string{"saferm", "help", jsonFlag}},
			{arguments: []string{"saferm", "config", jsonFlag, "--unknown"}, jsonError: true},
		} {
			command := newCommand()

			var standardOutput, diagnostics bytes.Buffer

			command.Writer, command.ErrWriter = &standardOutput, &diagnostics
			if err := execute(t.Context(), command, failureCase.arguments); !errors.Is(err, errs.ErrInputInvalid) {
				t.Errorf("✗ option error for %v: %v", failureCase.arguments, err)
			}

			if standardOutput.Len() != 0 {
				t.Errorf("✗ rejected options emitted success output: %v", failureCase.arguments)
			}

			if json.Valid(diagnostics.Bytes()) != failureCase.jsonError || !strings.Contains(diagnostics.String(), appstrings.Text("error.inputInvalid")) {
				t.Errorf("✗ diagnostic format for %v: %q", failureCase.arguments, diagnostics.String())
			}
		}
	}

	if !t.Failed() {
		t.Log("✓ option failures honor command scope and format")
	}
}

// TestMisnamedCommands verifies invariant #3: Misnamed commands.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// An empty name, a name with spaces, a known command in capitals, and a path
// each return the unknown-command error with that name between quotation
// marks on the error stream. An unknown name followed by a JSON flag returns
// the invalid-input error. A known command with a surplus argument, and the
// version command with one, return the invalid-input error. An unknown name
// after the version switch returns the unknown-command error. None of them
// writes a result or creates a history database.
func TestMisnamedCommands(t *testing.T) {
	home := cliHome(t)

	for _, misnamed := range []struct {
		arguments []string
		failure   error
	}{
		{[]string{"saferm", ""}, errs.ErrCommandUnknown},
		{[]string{"saferm", "list all"}, errs.ErrCommandUnknown},
		{[]string{"saferm", "LIST"}, errs.ErrCommandUnknown},
		{[]string{"saferm", "./delete"}, errs.ErrCommandUnknown},
		{[]string{"saferm", "show", "--json"}, errs.ErrInputInvalid},
		{[]string{"saferm", "list", "surplus"}, errs.ErrInputInvalid},
		{[]string{"saferm", "version", "surplus"}, errs.ErrInputInvalid},
		{[]string{"saferm", "--version", "show"}, errs.ErrCommandUnknown},
	} {
		command := newCommand()

		var standardOutput, diagnostics bytes.Buffer

		command.Writer, command.ErrWriter = &standardOutput, &diagnostics
		if err := execute(t.Context(), command, misnamed.arguments); !errors.Is(err, misnamed.failure) {
			t.Errorf("✗ %q: %v", misnamed.arguments, err)
		}

		if standardOutput.Len() != 0 || !strings.Contains(diagnostics.String(), misnamed.failure.Error()) {
			t.Errorf("✗ output of %q: %q, %q", misnamed.arguments, standardOutput.String(), diagnostics.String())
		}

		if errors.Is(misnamed.failure, errs.ErrCommandUnknown) && !strings.HasPrefix(diagnostics.String(), strconv.Quote(misnamed.arguments[len(misnamed.arguments)-1])+":") {
			t.Errorf("✗ %q is not named: %q", misnamed.arguments, diagnostics.String())
		}
	}

	if _, err := os.Lstat(filepath.Join(home, config.Directory, config.Database)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("✗ a misnamed command created history: %v", err)
	}

	if !t.Failed() {
		t.Log("✓ a misnamed command is refused by name")
	}
}

// TestNoCommandWithoutSetup verifies invariant #4: No command without setup.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// With a configuration file that cannot be decoded, and again with no home
// directory, the command line with no command returns no error and writes
// exactly the page that the help command writes. Afterwards the SafeRM
// directory holds only the configuration file, with its bytes unchanged.
func TestNoCommandWithoutSetup(t *testing.T) {
	home := cliHome(t)
	configPath := filepath.Join(home, config.Directory, config.Filename)

	if err := os.Mkdir(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatalf("💣 fixture directory: %v", err)
	}

	writeCLIFile(t, configPath, "invalid = [")

	helpPage := invokeCLI(t, "", false, "help")
	if shownPage := invokeCLI(t, "", false); shownPage != helpPage {
		t.Errorf("✗ no command with unreadable settings: %q", shownPage)
	}

	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	if shownPage := invokeCLI(t, "", false); shownPage != helpPage {
		t.Errorf("✗ no command with no home directory: %q", shownPage)
	}

	assertCLIFile(t, configPath, "invalid = [")

	if directoryEntries, err := os.ReadDir(filepath.Dir(configPath)); err != nil || len(directoryEntries) != 1 {
		t.Errorf("✗ no command created files: %v, %v", directoryEntries, err)
	}

	if !t.Failed() {
		t.Log("✓ no command shows the help page without settings or history")
	}
}

// TestLiteralPaths verifies invariant #5: Literal paths.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Deleting a missing file whose path holds spaces and backslashes fails with
// the inspection error. On Windows the backslashes are the path's own
// separators, and elsewhere one stands in the file's name. The text diagnostic
// holds the path once, between quotation marks and with every backslash once,
// and the JSON diagnostic decodes to text that holds the same.
func TestLiteralPaths(t *testing.T) {
	home := cliHome(t)

	missingPath := filepath.Join(home, "folder with spaces", "missing file.txt")
	if runtime.GOOS != "windows" {
		missingPath = filepath.Join(home, "folder with spaces", `back\slash file.txt`)
	}

	quotedPath := `"` + missingPath + `"`

	for _, asJSON := range []bool{false, true} {
		arguments := []string{"saferm", "delete", missingPath, "remove"}
		if asJSON {
			arguments = append(arguments, "--json")
		}

		command := newCommand()

		var standardOutput, diagnostics bytes.Buffer

		command.Writer, command.ErrWriter = &standardOutput, &diagnostics
		if err := execute(t.Context(), command, arguments); !errors.Is(err, errs.ErrFileInspect) || standardOutput.Len() != 0 {
			t.Errorf("✗ missing path: %v, %q", err, standardOutput.String())
		}

		diagnostic := diagnostics.String()

		if asJSON {
			var decoded struct {
				Error string `json:"error"`
			}

			if err := json.Unmarshal(diagnostics.Bytes(), &decoded); err != nil {
				t.Errorf("✗ diagnostic JSON: %v", err)
			}

			diagnostic = decoded.Error
		}

		if strings.Count(diagnostic, missingPath) != 1 || !strings.Contains(diagnostic, quotedPath) || strings.Contains(diagnostic, strings.ReplaceAll(missingPath, `\`, `\\`)+`"`) {
			t.Errorf("✗ diagnostic does not hold the literal path %s: %q", quotedPath, diagnostic)
		}
	}

	if !t.Failed() {
		t.Log("✓ diagnostics hold literal paths")
	}
}
