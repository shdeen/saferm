package release

// Invariants tested:
//  1. Linked release version: When a release build sets the release version through the linker, the reported version is exactly that version, even one of 2 or higher, which Go's build information cannot carry for a module path without a major version suffix.

import "testing"

// TestLinkedReleaseVersion verifies invariant #1: Linked release version.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With the release version set to 2.0.0, as the linker sets it in a release build,
// Version returns exactly 2.0.0.
func TestLinkedReleaseVersion(t *testing.T) {
	const linkedVersion = "2.0.0"

	builtVersion := releaseVersion

	t.Cleanup(func() { releaseVersion = builtVersion })

	releaseVersion = linkedVersion

	if reportedVersion := Version(); reportedVersion != linkedVersion {
		t.Errorf("✗ the reported version is %q, not the linked release version %s", reportedVersion, linkedVersion)
	}

	if !t.Failed() {
		t.Log("✓ a release build reports the release version that the linker set")
	}
}
