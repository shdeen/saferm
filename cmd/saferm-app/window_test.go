package main

// Invariants tested:
//  1. Activation hand-over: What a launch asked the frontend to show is handed over once. A later launch that names nothing leaves it waiting, and a later launch that names another action replaces it.
//  2. Build version: The service reports the build's version, and the text of About SafeRM holds that version once.

import (
	"strings"
	"testing"

	"github.com/shdeen/saferm/cmd/saferm-app/desktop"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/release"
	"github.com/shdeen/saferm/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// TestActivationHandover verifies invariant #1: Activation hand-over.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A service that holds an activation with an ID, a decision, and a diagnostic
// returns exactly that activation to the first request for it and the empty
// activation to the second.
func TestActivationHandover(t *testing.T) {
	service := &WindowService{activation: desktop.Activation{ID: 42, Decision: store.ApproveDecision, Failure: "changed"}}

	if firstTake := service.TakeReview(); firstTake.ID != 42 || firstTake.Decision != store.ApproveDecision || firstTake.Failure != "changed" {
		t.Errorf("✗ activation was lost: %+v", firstTake)
	}

	if secondTake := service.TakeReview(); secondTake.ID != 0 || secondTake.Decision != "" || secondTake.Failure != "" {
		t.Errorf("✗ activation was repeated: %+v", secondTake)
	}

	if !t.Failed() {
		t.Log("✓ an activation is handed over once")
	}
}

// TestWaitingActivation verifies invariant #1: Activation hand-over.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// After a second launch that names action 22 with a diagnostic, and then a
// launch of the program alone, the first request returns action 22 with its
// diagnostic. After launches that name action 22 and then action 23, the first
// request returns action 23.
func TestWaitingActivation(t *testing.T) {
	application.New(application.Options{Name: "SafeRM"})

	service := &WindowService{}
	service.activate(application.SecondInstanceData{Args: []string{"saferm-app", "--review", "22", "--failure=changed"}})
	service.activate(application.SecondInstanceData{Args: []string{"saferm-app"}})

	if waiting := service.TakeReview(); waiting.ID != 22 || waiting.Failure != "changed" {
		t.Errorf("✗ a launch that names nothing displaced the waiting activation: %+v", waiting)
	}

	service.activate(application.SecondInstanceData{Args: []string{"saferm-app", "--review", "22"}})
	service.activate(application.SecondInstanceData{Args: []string{"saferm-app", "--review", "23"}})

	if latest := service.TakeReview(); latest.ID != 23 {
		t.Errorf("✗ the later named launch did not replace the earlier one: %+v", latest)
	}

	if !t.Failed() {
		t.Log("✓ a waiting activation survives a launch that names nothing")
	}
}

// TestBuildVersion verifies invariant #2: Build version.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The service reports the version of the build, or the catalog's marker for an
// unset value when the build carries none, and the text of About SafeRM holds
// the reported version exactly once.
func TestBuildVersion(t *testing.T) {
	service := &WindowService{}

	version := release.Version()
	if version == "" {
		version = appstrings.Text("display.unset")
	}

	if serviceVersion := service.Version(); serviceVersion != version {
		t.Errorf("✗ reported version %q, want %q", serviceVersion, version)
	}

	if occurrences := strings.Count(service.formatAbout(), version); occurrences != 1 {
		t.Errorf("✗ About text %q holds the version %d times", service.formatAbout(), occurrences)
	}

	if !t.Failed() {
		t.Log("✓ the service and About SafeRM show the build's version")
	}
}
