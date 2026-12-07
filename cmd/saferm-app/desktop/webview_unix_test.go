//go:build darwin || linux

package desktop

// Invariants tested:
//  1. No runtime requirement: On macOS and Linux, a launch never waits for the WebView2 Runtime.

import "testing"

// TestNoRequirement verifies invariant #1: No runtime requirement.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// RequireWebView returns true and nil.
func TestNoRequirement(t *testing.T) {
	if hasWebView, err := RequireWebView(); !hasWebView || err != nil {
		t.Errorf("✗ the launch waits for the WebView2 Runtime: %v, %v", hasWebView, err)
	}

	if !t.Failed() {
		t.Log("✓ the launch needs no WebView2 Runtime")
	}
}
