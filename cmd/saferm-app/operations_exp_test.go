package main

// Invariants tested:
//  1. Missing request: A call that carries no request fails with the missing-input error and changes nothing.

import (
	"strings"
	"testing"

	"github.com/shdeen/saferm/internal/errs"
)

// TestMissingRequest verifies invariant #1: Missing request.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Running no request returns a failed outcome whose error text is the
// missing-input error, with an empty result, and the history list stays empty.
func TestMissingRequest(t *testing.T) {
	prepareHome(t)

	service := OperationService{}

	response := service.Run(t.Context(), nil)
	if response.Outcome != Failed || !strings.Contains(response.Error, errs.ErrInputMissing.Error()) || response.Result.Actions != nil {
		t.Errorf("✗ response to no request: %+v", response)
	}

	if actionPage, err := service.List(t.Context(), "", "", 1, 0); err != nil || actionPage.Total != 0 {
		t.Errorf("✗ history after no request: %+v, %v", actionPage, err)
	}

	if !t.Failed() {
		t.Log("✓ a missing request fails and records nothing")
	}
}
