package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/shdeen/saferm/internal/errs"
)

// Invariants tested:
//  1. Settings persistence: Accepted edits create the configuration and preserve unchanged values.
//  2. Invalid settings: Invalid directory or retention edits do not alter the configuration.
//  3. Directory validation: Only existing directories are accepted, including home-relative paths.
//  4. Replaced values on save: Saving a change writes the embedded values in place of values that can't be applied.
//  5. Preference persistence: Saving changes only the preferences that the save supplies, and a saved zero or false is still zero or false after a reload.

// TestUpdate verifies invariant #1: Settings persistence.
// Test class: Expanded.
// Test layer: Coverage.
// What is under test:
// Setting retention creates an external configuration with the default trash
// path. A later change to the trash directory and review patterns survives
// reloading, including empty and repeated patterns, and retains the prior
// retention period. Supplying an empty pattern list clears it.
func TestUpdate(t *testing.T) {
	homeDirectory := t.TempDir()
	retentionDays := 42

	settings, err := Update(context.Background(), homeDirectory, &Settings{RetainPeriod: &retentionDays})
	if err != nil {
		t.Fatalf("💣 update failed: %v", err)
	}

	defaults, err := Decode(DefaultDocument)
	if err != nil {
		t.Fatalf("💣 decode defaults: %v", err)
	}

	if !settings.External || *settings.RetainPeriod != retentionDays || !reflect.DeepEqual(settings.TrashPath, defaults.TrashPath) {
		t.Errorf("✗ saved settings: %#v", settings)
	}

	trashDirectory := t.TempDir()
	reviewPaths := []string{"", "any value", "**/.git/", "any value"}

	_, err = Update(context.Background(), homeDirectory, &Settings{TrashPath: &trashDirectory, RequireReview: reviewPaths})
	if err != nil {
		t.Fatalf("💣 update failed: %v", err)
	}

	settings, err = Load(homeDirectory)
	if err != nil {
		t.Fatalf("💣 reload failed: %v", err)
	}

	if *settings.TrashPath != trashDirectory || *settings.RetainPeriod != retentionDays || !reflect.DeepEqual(settings.RequireReview, reviewPaths) {
		t.Errorf("✗ edits did not survive reload: %#v", settings)
	}

	settings, err = Update(context.Background(), homeDirectory, &Settings{RequireReview: []string{}})
	if err != nil || len(settings.RequireReview) != 0 {
		t.Errorf("✗ clearing review paths: %#v, %v", settings, err)
	}

	if !t.Failed() {
		t.Log("✓ accepted edits persist without replacing unchanged values")
	}
}

// TestUpdateRejectsInvalidSettings verifies invariant #2: Invalid settings.
// Test class: Expanded.
// Test layer: Coverage.
// What is under test:
// A nonexistent directory and a negative retention period leave the file unchanged.
func TestUpdateRejectsInvalidSettings(t *testing.T) {
	homeDirectory := t.TempDir()
	if err := Setup(context.Background(), homeDirectory, false); err != nil {
		t.Fatalf("💣 setup: %v", err)
	}

	missingDirectory := filepath.Join(homeDirectory, "missing")

	invalidRetention := -1
	for _, changes := range []Settings{{TrashPath: &missingDirectory}, {RetainPeriod: &invalidRetention}} {
		if _, err := Update(context.Background(), homeDirectory, &changes); !errors.Is(err, errs.ErrConfigInvalid) {
			t.Errorf("✗ invalid setting accepted: %v", err)
		}
	}

	document, err := os.ReadFile(filepath.Join(homeDirectory, Directory, Filename))
	if err != nil {
		t.Fatalf("💣 read configuration: %v", err)
	}

	if string(document) != DefaultDocument {
		t.Error("✗ rejected edits changed the file")
	}

	if !t.Failed() {
		t.Log("✓ rejected edits preserve the file")
	}
}

// TestDirectoryExists verifies invariant #3: Directory validation.
// Test class: Expanded.
// Test layer: Coverage.
// What is under test:
// An absolute directory and the home-relative directory both exist. A regular
// file, a child path beneath a regular file, an empty path, and an absent path
// each return false without an inspection error.
func TestDirectoryExists(t *testing.T) {
	homeDirectory := t.TempDir()

	filePath := filepath.Join(homeDirectory, "file")
	if err := os.WriteFile(filePath, []byte("contents"), 0o600); err != nil {
		t.Fatalf("💣 fixture: %v", err)
	}

	for _, directoryCase := range []struct {
		path   string
		exists bool
	}{{homeDirectory, true}, {"~/", true}, {filePath, false}, {filePath + "/child", false}, {"", false}, {filepath.Join(homeDirectory, "missing"), false}} {
		directoryExists, err := DirectoryExists(homeDirectory, directoryCase.path)
		if err != nil || directoryExists != directoryCase.exists {
			t.Errorf("✗ %q: exists=%v, error=%v", directoryCase.path, directoryExists, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ only existing directories pass validation")
	}
}

// TestUpdateReplacesInvalidValues verifies invariant #4: Replaced values on save.
// Test class: Expanded.
// Test layer: Coverage.
// What is under test:
// Saving a change to a file whose trash path and retention period can't be
// applied writes the embedded values in their place, keeps the change, and
// reports no replaced value, either in the returned settings or after a reload.
func TestUpdateReplacesInvalidValues(t *testing.T) {
	homeDirectory := t.TempDir()
	blockingFile := filepath.Join(homeDirectory, "blocking-file")

	if err := os.WriteFile(blockingFile, []byte("contents"), 0o600); err != nil {
		t.Fatalf("💣 blocking file: %v", err)
	}

	writeSettings(t, homeDirectory, "trash-path = '"+blockingFile+"'\nretain-period = -5\n")

	defaults, err := Decode(DefaultDocument)
	if err != nil {
		t.Fatalf("💣 decode defaults: %v", err)
	}

	reviewPaths := []string{"**/.git/"}

	saved, err := Update(context.Background(), homeDirectory, &Settings{RequireReview: reviewPaths})
	if err != nil {
		t.Fatalf("✗ update: %v", err)
	}

	reloaded, err := Load(homeDirectory)
	if err != nil {
		t.Fatalf("✗ reload: %v", err)
	}

	for _, settings := range []Settings{saved, reloaded} {
		if !reflect.DeepEqual(settings.TrashPath, defaults.TrashPath) || !reflect.DeepEqual(settings.RetainPeriod, defaults.RetainPeriod) || !reflect.DeepEqual(settings.RequireReview, reviewPaths) {
			t.Errorf("✗ saved settings: %#v", settings)
		}

		if settings.InvalidTrashPath != "" || settings.InvalidRetainPeriod != "" {
			t.Errorf("✗ replaced values still reported: %q, %q", settings.InvalidTrashPath, settings.InvalidRetainPeriod)
		}
	}

	if !t.Failed() {
		t.Log("✓ saving writes applicable values")
	}
}

// TestUpdatePreferences verifies invariant #5: Preference persistence.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Saving a list limit and a notification preference stores both. Saving only
// a retention period afterwards leaves both as saved, in the returned settings
// and after a reload. Saving a limit of zero and a preference of false stores
// zero and false, which a later save of only the review rules also leaves in
// place. A negative list limit is refused and leaves the file unchanged.
func TestUpdatePreferences(t *testing.T) {
	homeDirectory := t.TempDir()
	listLimit, noNotify := 5, true

	if _, err := Update(context.Background(), homeDirectory, &Settings{ListLimit: &listLimit, CLINoNotify: &noNotify}); err != nil {
		t.Fatalf("💣 save preferences: %v", err)
	}

	retentionDays := 12

	saved, err := Update(context.Background(), homeDirectory, &Settings{RetainPeriod: &retentionDays})
	if err != nil {
		t.Errorf("✗ save retention alone: %v", err)
	}

	reloaded, err := Load(homeDirectory)
	if err != nil {
		t.Errorf("✗ reload: %v", err)
	}

	for _, settings := range []Settings{saved, reloaded} {
		if settings.ListLimit == nil || *settings.ListLimit != listLimit || settings.CLINoNotify == nil || *settings.CLINoNotify != noNotify || settings.RetainPeriod == nil || *settings.RetainPeriod != retentionDays {
			t.Errorf("✗ an omitted preference changed: %v, %v, %v", settings.ListLimit, settings.CLINoNotify, settings.RetainPeriod)
		}
	}

	zeroLimit, notify := 0, false
	if _, err = Update(context.Background(), homeDirectory, &Settings{ListLimit: &zeroLimit, CLINoNotify: &notify}); err != nil {
		t.Errorf("✗ save zero and false: %v", err)
	}

	if _, err = Update(context.Background(), homeDirectory, &Settings{RequireReview: []string{"**/.git/"}}); err != nil {
		t.Errorf("✗ save review rules alone: %v", err)
	}

	reloaded, err = Load(homeDirectory)
	if err != nil || reloaded.ListLimit == nil || *reloaded.ListLimit != 0 || reloaded.CLINoNotify == nil || *reloaded.CLINoNotify || reloaded.InvalidListLimit != "" || reloaded.InvalidCLINoNotify != "" {
		t.Errorf("✗ zero and false did not survive: %v, %v, %v", reloaded.ListLimit, reloaded.CLINoNotify, err)
	}

	document, err := os.ReadFile(filepath.Join(homeDirectory, Directory, Filename))
	if err != nil {
		t.Fatalf("💣 read configuration: %v", err)
	}

	negativeLimit := -1
	if _, err = Update(context.Background(), homeDirectory, &Settings{ListLimit: &negativeLimit}); !errors.Is(err, errs.ErrConfigInvalid) {
		t.Errorf("✗ negative list limit accepted: %v", err)
	}

	if unchanged, err := os.ReadFile(filepath.Join(homeDirectory, Directory, Filename)); err != nil || string(unchanged) != string(document) {
		t.Errorf("✗ a refused limit changed the file: %q, %v", unchanged, err)
	}

	if !t.Failed() {
		t.Log("✓ a save changes only the preferences it supplies")
	}
}
