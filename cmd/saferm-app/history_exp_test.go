package main

// Invariants tested:
//  1. Invalid list filters: Unsupported types and statuses fail before returning history.
//  2. Bounded pages: Arbitrary pagination input cannot panic or expose an invalid empty page.
//  3. Refused locations: An ID that is no positive whole number, and a status filter that names no status, fail before any location is returned.
//  4. Absent locations: In an empty history, no ID, filter, or page size gives a location that exists, and none panics.

import (
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
)

// TestInvalidFilters verifies invariant #1: Invalid list filters.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// An unknown type, unknown status name, or negative status number returns
// ErrInputInvalid.
func TestInvalidFilters(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	service := OperationService{}
	for _, filter := range []struct{ actionType, status string }{{"erase", ""}, {"", "unknown"}, {"delete", "-1"}} {
		_, err := service.List(t.Context(), filter.actionType, filter.status, 1, 20)
		if !errors.Is(err, errs.ErrInputInvalid) {
			t.Errorf("✗ filter %+v accepted: %v", filter, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ unsupported filters retain shared validation")
	}
}

// TestRefusedLocations verifies invariant #3: Refused locations.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Locating action 0, action -4, and action 1 under the status filter
// "unknown" each returns the invalid-input error and a location that does not
// exist.
func TestRefusedLocations(t *testing.T) {
	homeDirectory := prepareHome(t)
	service := OperationService{}

	deleteResponse := service.Run(t.Context(), &saferm.Request{Command: saferm.Delete, Source: writeServiceFile(t, filepath.Join(homeDirectory, "document"), "contents"), Reason: "record an action"})
	if deleteResponse.Outcome != Completed || len(deleteResponse.Result.Actions) != 1 || deleteResponse.Result.Actions[0].ID != 1 {
		t.Fatalf("💣 no recorded action to locate: %+v", deleteResponse)
	}

	for _, refusedInput := range []struct {
		actionID int64
		status   string
	}{{0, ""}, {-4, ""}, {1, "unknown"}} {
		location, err := service.Locate(t.Context(), refusedInput.actionID, "", refusedInput.status, 20)
		if !errors.Is(err, errs.ErrInputInvalid) || location.Exists {
			t.Errorf("✗ location of %+v: %+v, %v", refusedInput, location, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ unusable IDs and status filters are refused")
	}
}

// FuzzEmptyPages verifies invariant #2: Bounded pages.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// For any requested page and size, an empty history returns page one with no actions
// or error. The page size is between 1 and 100 and equals 20 for a nonpositive size.
func FuzzEmptyPages(f *testing.F) {
	f.Add(0, 0)
	f.Add(math.MaxInt, math.MaxInt)
	f.Add(math.MinInt, math.MinInt)
	f.Fuzz(checkEmptyPage)
}

// FuzzAbsentLocations checks invariant #4: Absent locations.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// With an empty history, locating any ID under any type filter, status filter,
// and page size returns a location that does not exist, with or without an
// error, and never a page.
func FuzzAbsentLocations(f *testing.F) {
	f.Add(int64(1), "", "", 20)
	f.Add(int64(math.MaxInt64), "delete", "pending", 0)
	f.Add(int64(math.MinInt64), "move", "9", math.MinInt)
	f.Fuzz(checkAbsentLocation)
}

// checkAbsentLocation uses an empty test home and checks that locating the ID yields an
// empty location for the supplied filters and page size.
func checkAbsentLocation(t *testing.T, actionID int64, actionType, status string, pageSize int) {
	t.Helper()
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	service := OperationService{}

	location, _ := service.Locate(t.Context(), actionID, actionType, status, pageSize)
	if location.Exists || location.Page != 0 || location.TypeFilter != "" || location.StatusFilter != "" {
		t.Errorf("✗ location in an empty history: %+v", location)
	}

	if !t.Failed() {
		t.Log("✓ nothing is located in an empty history")
	}
}

// checkEmptyPage lists an empty history for the supplied page number and size and
// checks the page bounds and default size.
func checkEmptyPage(t *testing.T, requestedPage, requestedSize int) {
	t.Helper()
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	service := OperationService{}

	actionPage, err := service.List(t.Context(), "", "", requestedPage, requestedSize)
	if err != nil || actionPage.Page != 1 || actionPage.Total != 0 || len(actionPage.Actions) != 0 || actionPage.PageSize < 1 || actionPage.PageSize > 100 {
		t.Errorf("✗ invalid empty page: %+v, %v", actionPage, err)
	}

	if requestedSize <= 0 && actionPage.PageSize != 20 {
		t.Errorf("✗ missing default page size: %d", actionPage.PageSize)
	}

	if !t.Failed() {
		t.Log("✓ arbitrary pagination remains bounded")
	}
}
