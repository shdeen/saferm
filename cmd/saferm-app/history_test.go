package main

// Invariants tested:
//  1. Operation pages: Pending actions precede other actions across pages, with newest actions first within each group.
//  2. Page bounds: Empty and out-of-range pages remain usable, and omitted page size means twenty actions.
//  3. Page size: The configured list limit of the command line does not change the size of a page.
//  4. Action location: An action is located on its page under pending-first ordering, with each supplied filter kept only when the action matches it, and a missing action is reported as absent.

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/store"
)

// TestOperationPages verifies invariant #1: Operation pages.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With 23 pending and 22 completed deletes, page one has 20 pending actions, IDs 23
// through 4. Page two starts with IDs 3, 2, and 1 followed by ID 45. Filtering for
// completed deletes gives 22 matches and zero pending.
func TestOperationPages(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	history, err := store.Open(t.Context(), filepath.Join(homeDirectory, config.Directory, config.Database))
	if err != nil {
		t.Fatalf("💣 history setup: %v", err)
	}

	for actionIndex := range 45 {
		status := store.Completed
		if actionIndex < 23 {
			status = store.Pending
		}

		action := store.Action{Type: store.DeleteType, Status: status, Source: homeDirectory, Reason: "pagination", TrashID: strconv.Itoa(actionIndex)}
		if err := history.Create(t.Context(), &action); err != nil {
			t.Fatalf("💣 action setup: %v", err)
		}
	}

	if err := history.Close(); err != nil {
		t.Fatalf("💣 close setup: %v", err)
	}

	service := OperationService{}

	firstPage, err := service.List(t.Context(), "", "", 1, 0)
	if err != nil || firstPage.Total != 45 || firstPage.Pending != 23 || len(firstPage.Actions) != 20 {
		t.Fatalf("💣 unusable first page: %+v, %v", firstPage, err)
	}

	if firstPage.Actions[0].ID != 23 || firstPage.Actions[19].ID != 4 {
		t.Errorf("✗ pending ordering: %+v", firstPage.Actions)
	}

	secondPage, err := service.List(t.Context(), "", "", 2, 20)
	if err != nil || len(secondPage.Actions) != 20 {
		t.Fatalf("💣 unusable second page: %+v, %v", secondPage, err)
	}

	if secondPage.Actions[0].ID != 3 || secondPage.Actions[2].ID != 1 || secondPage.Actions[3].ID != 45 {
		t.Errorf("✗ ordering across pages: %+v", secondPage.Actions)
	}

	filteredPage, err := service.List(t.Context(), "delete", "completed", 1, 20)
	if err != nil || filteredPage.Total != 22 || filteredPage.Pending != 0 {
		t.Errorf("✗ shared filters: %+v, %v", filteredPage, err)
	}

	if !t.Failed() {
		t.Log("✓ pending operations precede completed operations across pages")
	}
}

// TestPageBounds verifies invariant #2: Page bounds.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// An empty history returns a non-nil empty list on page one, with zero matches and a
// page size of 20 for every requested page number.
func TestPageBounds(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	service := OperationService{}
	for _, requestedPage := range []int{-1, 0, 1, 999999} {
		actionPage, err := service.List(t.Context(), "", "", requestedPage, 0)
		if err != nil || actionPage.Page != 1 || actionPage.PageSize != 20 || actionPage.Total != 0 || actionPage.Actions == nil {
			t.Errorf("✗ empty page %d: %+v, %v", requestedPage, actionPage, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ empty pages normalize without losing the default page size")
	}
}

// TestPageSize verifies invariant #3: Page size.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With a configured list limit of 3 and 25 recorded actions, a page of the
// default size holds 20 actions and reports a total of 25.
func TestPageSize(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	configPath := filepath.Join(homeDirectory, config.Directory, config.Filename)
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatalf("💣 configuration directory: %v", err)
	}

	if err := os.WriteFile(configPath, []byte("list-limit = 3\n"), 0o600); err != nil {
		t.Fatalf("💣 configuration: %v", err)
	}

	history, err := store.Open(t.Context(), filepath.Join(homeDirectory, config.Directory, config.Database))
	if err != nil {
		t.Fatalf("💣 history setup: %v", err)
	}

	for actionIndex := range 25 {
		action := store.Action{Type: store.DeleteType, Status: store.Completed, Source: homeDirectory, Reason: "page size", TrashID: strconv.Itoa(actionIndex)}
		if err := history.Create(t.Context(), &action); err != nil {
			t.Fatalf("💣 action setup: %v", err)
		}
	}

	if err := history.Close(); err != nil {
		t.Fatalf("💣 close setup: %v", err)
	}

	service := OperationService{}

	actionPage, err := service.List(t.Context(), "", "", 1, 0)
	if err != nil || len(actionPage.Actions) != 20 || actionPage.Total != 25 || actionPage.PageSize != 20 {
		t.Errorf("✗ page under a list limit of 3: %d actions of %d, size %d, %v", len(actionPage.Actions), actionPage.Total, actionPage.PageSize, err)
	}

	if !t.Failed() {
		t.Log("✓ the list limit of the command line leaves the page size alone")
	}
}

// TestActionLocation verifies invariant #4: Action location.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The page number follows pending-first ordering and descending IDs within each
// group. A zero size uses 20 actions per page, while a size of 100 fits all 45.
// Matching filters remain, mismatched filters are cleared, and the page number
// reflects the remaining filters. A missing ID returns an empty location without an
// error.
func TestActionLocation(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv("USERPROFILE", homeDirectory)

	history, err := store.Open(t.Context(), filepath.Join(homeDirectory, config.Directory, config.Database))
	if err != nil {
		t.Fatalf("💣 history setup: %v", err)
	}

	for actionIndex := range 45 {
		status := store.Completed
		if actionIndex < 23 {
			status = store.Pending
		}

		action := store.Action{Type: store.DeleteType, Status: status, Source: homeDirectory, Reason: "location", TrashID: strconv.Itoa(actionIndex)}
		if err := history.Create(t.Context(), &action); err != nil {
			t.Fatalf("💣 action setup: %v", err)
		}
	}

	if err := history.Close(); err != nil {
		t.Fatalf("💣 close setup: %v", err)
	}

	service := OperationService{}

	for _, expectedLocation := range []struct {
		actionID           int64
		actionType, status string
		pageSize           int
		location           ActionLocation
	}{
		{23, "", "", 20, ActionLocation{Exists: true, Page: 1}},
		{3, "", "", 20, ActionLocation{Exists: true, Page: 2}},
		{24, "", "", 20, ActionLocation{Exists: true, Page: 3}},
		{24, "", "", 0, ActionLocation{Exists: true, Page: 3}},
		{24, "", "", 100, ActionLocation{Exists: true, Page: 1}},
		{30, "delete", "completed", 20, ActionLocation{Exists: true, TypeFilter: "delete", StatusFilter: "completed", Page: 1}},
		{30, "delete", "pending", 20, ActionLocation{Exists: true, TypeFilter: "delete", Page: 2}},
		{30, "move", "pending", 20, ActionLocation{Exists: true, Page: 2}},
		{999, "delete", "completed", 20, ActionLocation{}},
	} {
		location, locateErr := service.Locate(t.Context(), expectedLocation.actionID, expectedLocation.actionType, expectedLocation.status, expectedLocation.pageSize)
		if locateErr != nil || location != expectedLocation.location {
			t.Errorf("✗ action %d under %q, %q, size %d: %+v, %v", expectedLocation.actionID, expectedLocation.actionType, expectedLocation.status, expectedLocation.pageSize, location, locateErr)
		}
	}

	if !t.Failed() {
		t.Log("✓ actions are located on their pages under the filters that include them")
	}
}
