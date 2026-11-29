//go:build darwin

package main

// Invariants tested:
//  1. Menu commands: The macOS menu bar holds Close, the Window menu, the text commands of Edit with speech, the zoom and full-screen commands of View, and Learn More.
//  2. About command: The About item of the macOS menu bar runs the application's own handler, which shows the build's version, and not the system's panel.

import (
	"testing"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// TestMenuCommands verifies invariant #1: Menu commands.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The menu bar holds an item for each of these: Close, Minimize, Undo, Redo,
// Cut, Copy, Paste, Delete, Select All, Start Speaking, Stop Speaking, Actual
// Size, Zoom In, Zoom Out, and Toggle Full Screen. It also holds an item with
// the catalog's Learn More label.
func TestMenuCommands(t *testing.T) {
	application.New(application.Options{Name: "SafeRM"})

	menu := newApplicationMenu(&WindowService{})

	for _, role := range []application.Role{
		application.CloseWindow, application.Minimise, application.Undo, application.Redo, application.Cut, application.Copy, application.Paste,
		application.Delete, application.SelectAll, application.StartSpeaking, application.StopSpeaking,
		application.ResetZoom, application.ZoomIn, application.ZoomOut, application.ToggleFullscreen,
	} {
		if menu.FindByRole(role) == nil {
			t.Errorf("✗ the menu bar lacks the command of role %d", role)
		}
	}

	if menu.FindByLabel(appstrings.Text("menu.learnMore")) == nil {
		t.Errorf("✗ the menu bar lacks Learn More")
	}

	if !t.Failed() {
		t.Log("✓ the menu bar holds its commands")
	}
}

// TestAboutCommand verifies invariant #2: About command.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The menu bar holds the About item under the application's name, and no item
// has the About role, which macOS answers with its own panel in place of the
// item's handler.
func TestAboutCommand(t *testing.T) {
	application.New(application.Options{Name: "SafeRM"})

	menu := newApplicationMenu(&WindowService{})

	if menu.FindByLabel("About SafeRM") == nil {
		t.Errorf("✗ the menu bar lacks the About item")
	}

	if menu.FindByRole(application.About) != nil {
		t.Errorf("✗ the About item has the role that opens the system's panel")
	}

	if !t.Failed() {
		t.Log("✓ the About item runs the application's handler")
	}
}
