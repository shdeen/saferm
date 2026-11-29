package saferm

// Invariants tested:
//  1. Setup target: Setup counts only a configuration file as an existing configuration. A directory or a dangling link in the file's place makes setup fail and stays as it was.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
)

// TestSetupTarget verifies invariant #1: Setup target.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// With a directory at the configuration path, and with a symbolic link there
// that points nowhere, setup without reset returns the configuration read
// error with no notice, and the directory or link is still there afterwards.
// With a configuration file there, setup returns the notice and no error and
// leaves the file's bytes unchanged.
func TestSetupTarget(t *testing.T) {
	for _, occupant := range []string{"directory", "dangling link", "file"} {
		t.Run(occupant, func(t *testing.T) {
			home := isolateHome(t)
			configPath := filepath.Join(home, config.Directory, config.Filename)

			if err := os.Mkdir(filepath.Dir(configPath), 0o700); err != nil {
				t.Fatalf("💣 fixture directory: %v", err)
			}

			var err error

			switch occupant {
			case "directory":
				err = os.Mkdir(configPath, 0o700)
			case "dangling link":
				err = os.Symlink(filepath.Join(home, "absent.toml"), configPath)
			case "file":
				err = os.WriteFile(configPath, []byte("retain-period = 9\n"), 0o600)
			}

			if err != nil {
				t.Fatalf("💣 fixture occupant: %v", err)
			}

			before, err := os.Lstat(configPath)
			if err != nil {
				t.Fatalf("💣 inspect occupant: %v", err)
			}

			result, err := Run(t.Context(), &Request{Command: Config, Setup: true})
			if occupant == "file" {
				if err != nil || result.Notice == "" {
					t.Errorf("✗ setup with an existing file: %+v, %v", result, err)
				}

				assertFile(t, configPath, "retain-period = 9\n")
			} else if !errors.Is(err, errs.ErrConfigRead) || result.Notice != "" || result.Config != nil {
				t.Errorf("✗ setup with a %s in the file's place: %+v, %v", occupant, result, err)
			}

			if after, err := os.Lstat(configPath); err != nil || after.Mode() != before.Mode() {
				t.Errorf("✗ setup changed the %s: %v", occupant, err)
			}

			if !t.Failed() {
				t.Log("✓ setup case keeps its required outcome")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ only a configuration file satisfies setup")
	}
}
