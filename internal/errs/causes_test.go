package errs

// Invariants tested:
//  1. Only the accepted causes: An error has only the accepted causes when every error that it joins, at any depth, is one of them.

import (
	"errors"
	"fmt"
	"testing"
)

// TestOnlyCauses verifies invariant #1: Only the accepted causes.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// An accepted error, an accepted error under context, and a join of two
// accepted errors have only the accepted causes. An error that is not
// accepted, a join of an accepted error with another error, that join under
// context, an error that wraps an accepted error together with another cause,
// and no error at all do not.
func TestOnlyCauses(t *testing.T) {
	mixedErr := errors.Join(ErrConfirmation, ErrRuleMalformed)

	for _, testCase := range []struct {
		err          error
		hasOnlyThese bool
	}{
		{ErrConfirmation, true},
		{fmt.Errorf("%d: %w", 7, ErrConfirmation), true},
		{errors.Join(ErrConfirmation, fmt.Errorf("%d: %w", 7, ErrRestorePending)), true},
		{ErrRuleMalformed, false},
		{mixedErr, false},
		{fmt.Errorf("%d: %w", 7, mixedErr), false},
		{errors.Join(ErrRestorePending, mixedErr), false},
		{fmt.Errorf("%q: %w: %w", "/home/me/a", ErrConfirmation, ErrFileInspect), false},
		{nil, false},
	} {
		if hasOnlyThese := HasOnlyCauses(testCase.err, ErrConfirmation, ErrRestorePending); hasOnlyThese != testCase.hasOnlyThese {
			t.Errorf("✗ only the accepted causes in %v: got %v, want %v", testCase.err, hasOnlyThese, testCase.hasOnlyThese)
		}
	}

	if !t.Failed() {
		t.Log("✓ an error with any other cause is told apart")
	}
}
