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

// Page sizes govern the desktop history list.
//   - defaultPageSize: actions per page when the requested size is zero or negative
//   - maximumPageSize: maximum number of actions per page
const (
	defaultPageSize = 20
	maximumPageSize = 100
)

// ActionPage contains a page of filtered action history.
// The list uses Go field names. JSON and TypeScript use lower camel case,
// so PageSize becomes pageSize.
//   - Actions: the matching actions on this page
//   - Total: the number of matching actions on all pages
//   - Pending: the number of pending actions on all matching pages
//   - Page: the displayed page number, starting at one
//   - PageSize: the maximum number of actions on this page
type ActionPage struct {
	Actions  []store.Action `json:"actions"`
	Total    int            `json:"total"`
	Pending  int            `json:"pending"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

// List returns a page of matching actions, with pending actions first and IDs
// descending within each group. It clamps the page number between one and the last
// page. A nonpositive size selects 20 actions per page, and sizes above 100 select 100.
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

// listActions returns matching actions with pending actions first and IDs descending
// within each group.
func listActions(ctx context.Context, actionType, status string) ([]store.Action, error) {
	result, err := saferm.Run(ctx, &saferm.Request{Command: saferm.List, Type: actionType, Status: status})
	if err != nil {
		return nil, err
	}

	slices.SortFunc(result.Actions, compareActions)

	return result.Actions, nil
}

// limitPageSize returns the requested number of actions per page, capped at 100. Zero
// and negative sizes select the default of 20.
func limitPageSize(pageSize int) int {
	if pageSize <= 0 {
		return defaultPageSize
	}

	return min(pageSize, maximumPageSize)
}

// compareActions returns a negative, zero, or positive value according to the history
// order of the two actions. Pending actions come first, then descending IDs decide the
// order within each group.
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

// ActionLocation identifies the history page and filters that reveal an action.
// The list uses Go field names. JSON and TypeScript use lower camel case,
// so TypeFilter becomes typeFilter.
//   - Exists: whether history contains the action
//   - TypeFilter: the requested action type if it matches, or an empty filter
//   - StatusFilter: the requested status if it matches, or an empty filter
//   - Page: the page number starting at one, or zero for a missing action
type ActionLocation struct {
	Exists       bool   `json:"exists"`
	TypeFilter   string `json:"typeFilter"`
	StatusFilter string `json:"statusFilter"`
	Page         int    `json:"page"`
}

// Locate returns the page containing the action ID at the requested page size. It drops
// filters that exclude the action and returns an empty location without an error if the
// action is absent.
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

// findAction returns the index of the action with the supplied ID, or -1 if it is
// absent.
func findAction(actions []store.Action, actionID int64) int {
	for actionIndex := range actions {
		if actions[actionIndex].ID == actionID {
			return actionIndex
		}
	}

	return -1
}
