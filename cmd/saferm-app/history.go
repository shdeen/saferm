package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// Page sizes that List applies.
const (
	defaultPageSize = 20
	maximumPageSize = 100
)

// ActionPage contains one page of the actions that match the List filters.
//
// Note: the fields are listed by their Go names. The generated TypeScript
// bindings spell the same fields in a different letter case.
//   - Total: the number of matching actions across all pages
//   - Pending: the number of matching actions that are pending
//   - Page: the 1-based page number, after clamping
//   - PageSize: the page size that List applied
type ActionPage struct {
	Actions  []store.Action `json:"actions"`
	Total    int            `json:"total"`
	Pending  int            `json:"pending"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

// List returns one page of the actions that match the type and status filters.
// Pending actions come first; pending actions and the remaining actions are each
// ordered newest first. A nonpositive page size becomes 20, a page size above
// 100 becomes 100, and the page number is clamped to the available pages.
func (*OperationService) List(ctx context.Context, actionType, status string, page, pageSize int) (ActionPage, error) {
	actions, err := listActions(ctx, actionType, status)
	if err != nil {
		return ActionPage{}, err
	}

	pageSize = limitPageSize(pageSize)
	pageCount := max(1, (len(actions)+pageSize-1)/pageSize)
	page = min(max(1, page), pageCount)
	pendingCount := 0

	for actionIndex := range actions {
		if actions[actionIndex].Status == store.Pending {
			pendingCount++
		}
	}

	startIndex := (page - 1) * pageSize
	endIndex := min(startIndex+pageSize, len(actions))

	return ActionPage{Actions: actions[startIndex:endIndex], Total: len(actions), Pending: pendingCount, Page: page, PageSize: pageSize}, nil
}

// listActions returns the actions that match the type and status filters in
// the order of the history list: pending actions first, and the newest first
// among the pending actions and among the others.
func listActions(ctx context.Context, actionType, status string) ([]store.Action, error) {
	result, err := saferm.Run(ctx, &saferm.Request{Command: saferm.List, Type: actionType, Status: status})
	if err != nil {
		return nil, err
	}

	slices.SortFunc(result.Actions, compareActions)

	return result.Actions, nil
}

// limitPageSize returns the page size that the history list applies for a
// requested one: 20 for a nonpositive size, and at most 100.
func limitPageSize(pageSize int) int {
	if pageSize <= 0 {
		return defaultPageSize
	}

	return min(pageSize, maximumPageSize)
}

// compareActions orders pending actions before all other actions, and orders
// the actions within each of those two groups by descending ID.
//
//nolint:gocritic // slices.SortFunc requires the slice element type as value parameters.
func compareActions(firstAction, secondAction store.Action) int {
	firstPending := firstAction.Status == store.Pending
	secondPending := secondAction.Status == store.Pending

	if firstPending != secondPending {
		if firstPending {
			return -1
		}

		return 1
	}

	return cmp.Compare(secondAction.ID, firstAction.ID)
}

// ActionLocation says where the history list shows one action.
//
// Note: the fields are listed by their Go names. The generated TypeScript
// bindings spell the same fields in a different letter case.
//   - Exists: whether history holds the action
//   - TypeFilter: the supplied type filter when the action matches it, and empty otherwise
//   - StatusFilter: the supplied status filter when the action matches it, and empty otherwise
//   - Page: the 1-based page that holds the action under TypeFilter and StatusFilter
type ActionLocation struct {
	Exists       bool   `json:"exists"`
	TypeFilter   string `json:"typeFilter"`
	StatusFilter string `json:"statusFilter"`
	Page         int    `json:"page"`
}

// Locate returns where List shows the action that has the ID, given the type
// and status filters in use and the page size. A filter that the action does
// not match is dropped, so that the action is on the returned page under the
// filters that the location keeps. Locate reports an ID that history does not
// hold as an action that does not exist, with no error.
func (*OperationService) Locate(ctx context.Context, actionID int64, actionType, status string, pageSize int) (ActionLocation, error) {
	viewResult, err := saferm.Run(ctx, &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(actionID, 10)})
	if errors.Is(err, errs.ErrActionMissing) || (err == nil && len(viewResult.Actions) == 0) {
		return ActionLocation{}, nil
	}

	if err != nil {
		return ActionLocation{}, err
	}

	location := ActionLocation{Exists: true, StatusFilter: status}
	if actionType == viewResult.Actions[0].Type {
		location.TypeFilter = actionType
	}

	actions, err := listActions(ctx, location.TypeFilter, status)
	if err != nil {
		return ActionLocation{}, err
	}

	listIndex := findAction(actions, actionID)
	if listIndex < 0 && status != "" {
		location.StatusFilter = ""

		if actions, err = listActions(ctx, location.TypeFilter, ""); err != nil {
			return ActionLocation{}, err
		}

		listIndex = findAction(actions, actionID)
	}

	if listIndex < 0 {
		// The record was removed after it was viewed.
		return ActionLocation{}, nil
	}

	location.Page = listIndex/limitPageSize(pageSize) + 1

	return location, nil
}

// findAction returns the position of the action that has the ID, or -1 when
// the actions hold none.
func findAction(actions []store.Action, actionID int64) int {
	for actionIndex := range actions {
		if actions[actionIndex].ID == actionID {
			return actionIndex
		}
	}

	return -1
}
