//go:build darwin || linux

package main

// Invariants tested:
//  1. Documentation address: Opening the documentation, from the service and from the Learn More menu item, hands https://saferm.app/docs to the system's URL opener.
//  2. Missing opener: Opening the documentation reports its own error when the system has no URL opener, and the Learn More menu item logs that error and sends it to the frontend.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// TestDocumentationAddress verifies invariant #1: Documentation address.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With a program of the system opener's name first on the search path, which
// records its argument, opening the documentation through the service returns
// no error and the recorded argument is exactly https://saferm.app/docs. A
// click on the Learn More menu item records the same argument.
func TestDocumentationAddress(t *testing.T) {
	application.New(application.Options{Name: "SafeRM"})

	service := &WindowService{}

	for _, openingControl := range []string{"service", "menu item"} {
		recordPath := installOpener(t)

		if openingControl == "service" {
			if err := service.OpenDocumentation(); err != nil {
				t.Errorf("✗ open the documentation: %v", err)
			}
		} else {
			service.learnMore(nil)
		}

		var (
			openedAddress []byte
			readErr       error
		)

		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if openedAddress, readErr = os.ReadFile(recordPath); readErr == nil && len(openedAddress) > 0 {
				break
			}
		}

		if string(openedAddress) != "https://saferm.app/docs" {
			t.Errorf("✗ address handed to the opener by the %s: %q, %v", openingControl, openedAddress, readErr)
		}
	}

	if !t.Failed() {
		t.Log("✓ the documentation address reaches the system's opener")
	}
}

// TestMissingOpener verifies invariant #2: Missing opener.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With a search path that holds no program at all, opening the documentation
// through the service returns the documentation-open error. A click on the
// Learn More menu item then appends that error to the diagnostic log and
// emits the failure event with the error's text.
func TestMissingOpener(t *testing.T) {
	home := prepareHome(t)

	t.Setenv("PATH", t.TempDir())

	application.New(application.Options{Name: "SafeRM"})

	service := &WindowService{}

	openErr := service.OpenDocumentation()
	if openErr == nil || !errors.Is(openErr, errs.ErrDocumentationOpen) {
		t.Fatalf("💣 open the documentation without an opener: %v", openErr)
	}

	recorder := failureRecorder{failures: make(chan string, 1)}
	application.Get().Event.On(failureEvent, recorder.receive)

	service.learnMore(nil)

	select {
	case failure := <-recorder.failures:
		if failure != openErr.Error() {
			t.Errorf("✗ failure sent to the frontend: %q, want %q", failure, openErr)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("✗ the menu item sent no failure to the frontend")
	}

	diagnostics, readErr := os.ReadFile(filepath.Join(home, config.Directory, "notifications.log"))
	if readErr != nil || !strings.Contains(string(diagnostics), errs.ErrDocumentationOpen.Error()) {
		t.Errorf("✗ the failure is not logged: %q, %v", diagnostics, readErr)
	}

	if !t.Failed() {
		t.Log("✓ a missing opener is reported, logged, and sent to the frontend")
	}
}

// failureRecorder collects failure events from the application.
//   - failures: channel for the error text of each event
type failureRecorder struct {
	failures chan string
}

// receive sends the event’s text to the recorder’s failures channel.
func (recorder failureRecorder) receive(event *application.CustomEvent) {
	failure, _ := event.Data.(string)
	recorder.failures <- failure
}

// installOpener puts a program of the system opener's name first on the
// search path and returns the path of the file in which that program records
// its argument.
func installOpener(t *testing.T) string {
	t.Helper()

	openerDirectory := t.TempDir()
	recordPath := filepath.Join(openerDirectory, "opened-address")

	openerName := "xdg-open"
	if runtime.GOOS == "darwin" {
		openerName = "open"
	}

	script := "#!/bin/sh\nprintf %s \"$1\" > \"" + recordPath + "\"\n"
	if err := os.WriteFile(filepath.Join(openerDirectory, openerName), []byte(script), 0o700); err != nil { //nolint:gosec // The recording opener is a program, so its owner must be able to run it.
		t.Fatalf("💣 recording opener: %v", err)
	}

	t.Setenv("PATH", openerDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))

	return recordPath
}
