package main

// Invariants tested:
//  1. Rule check: The desktop service reports a review pattern as malformed exactly when the shared review check does.
//  2. Shared settings: The settings that the desktop service saves are the settings that the shared configuration reports.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/review"
	"github.com/shdeen/saferm/internal/saferm"
)

// TestRuleCheck verifies invariant #1: Rule check.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The service reports "[abc" as malformed and "*.pem" as well formed, and its
// answer for each equals the answer of review.Malformed.
func TestRuleCheck(t *testing.T) {
	service := OperationService{}

	for pattern, isMalformed := range map[string]bool{"[abc": true, "*.pem": false} {
		if answer := service.RuleMalformed(pattern); answer != isMalformed || answer != review.Malformed(pattern) {
			t.Errorf("✗ %q malformed: %v", pattern, answer)
		}
	}

	if !t.Failed() {
		t.Log("✓ the desktop service uses the shared rule check")
	}
}

// TestSharedSettings verifies invariant #2: Shared settings.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A configuration file that holds neither command-line setting reports a list
// limit of 20 and a notification setting of false through the service. Saving
// a list limit of 5 and a notification setting of true, and then 0 and false,
// each makes a config request report exactly the saved pair. A later save of
// the retention period alone leaves the pair as it was saved.
func TestSharedSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	configPath := filepath.Join(home, config.Directory, config.Filename)
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatalf("💣 configuration directory: %v", err)
	}

	if err := os.WriteFile(configPath, []byte("trash-path = \"~/.saferm/trash\"\nretain-period = 30\nrequire-review = []\n"), 0o600); err != nil {
		t.Fatalf("💣 earlier configuration: %v", err)
	}

	service := OperationService{}

	loadedSettings, err := service.UpdateSettings(t.Context(), config.Settings{})
	if err != nil || loadedSettings.ListLimit == nil || loadedSettings.CLINoNotify == nil {
		t.Fatalf("💣 no settings to inspect: %+v, %v", loadedSettings, err)
	}

	if *loadedSettings.ListLimit != 20 || *loadedSettings.CLINoNotify {
		t.Errorf("✗ built-in values: %d, %v", *loadedSettings.ListLimit, *loadedSettings.CLINoNotify)
	}

	for _, savedPair := range []struct {
		limit    int
		noNotify bool
	}{{5, true}, {0, false}} {
		if _, err = service.UpdateSettings(t.Context(), config.Settings{ListLimit: &savedPair.limit, CLINoNotify: &savedPair.noNotify}); err != nil {
			t.Errorf("✗ save %+v: %v", savedPair, err)
		}

		retention := 45
		if _, err = service.UpdateSettings(t.Context(), config.Settings{RetainPeriod: &retention}); err != nil {
			t.Errorf("✗ save retention: %v", err)
		}

		configResult, reportErr := saferm.Run(t.Context(), &saferm.Request{Command: saferm.Config})
		if reportErr != nil || configResult.Config == nil || configResult.Config.ListLimit == nil || configResult.Config.CLINoNotify == nil {
			t.Fatalf("💣 no reported settings: %+v, %v", configResult, reportErr)
		}

		if *configResult.Config.ListLimit != savedPair.limit || *configResult.Config.CLINoNotify != savedPair.noNotify || *configResult.Config.RetainPeriod != retention {
			t.Errorf("✗ reported settings after %+v: %d, %v, %d", savedPair, *configResult.Config.ListLimit, *configResult.Config.CLINoNotify, *configResult.Config.RetainPeriod)
		}
	}

	if !t.Failed() {
		t.Log("✓ the shared configuration reports what the desktop service saved")
	}
}
