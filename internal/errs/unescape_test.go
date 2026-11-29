package errs

// Invariants tested:
//  1. Literal values: A diagnostic shows each quoted value with the value's own characters, and every other part of the diagnostic stays as written.

import (
	"fmt"
	"testing"
)

// TestUnescape verifies invariant #1: Literal values.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A Windows path, a path with spaces, and a value with a tab that an error
// quotes each come back between quotation marks with their own characters, so
// every backslash appears once. Two quoted paths in one diagnostic are both
// shown that way. A diagnostic with no quoted value, with a quotation mark
// that is never closed, or with an apostrophe comes back unchanged.
func TestUnescape(t *testing.T) {
	windowsPath, secondPath := `C:\Users\A B\notes.txt`, `D:\archive\notes.txt`

	for _, testCase := range []struct{ diagnostic, literal string }{
		{fmt.Errorf("%q: %w", windowsPath, ErrFileExists).Error(), `"` + windowsPath + `": ` + ErrFileExists.Error()},
		{fmt.Errorf("%q → %q: %w", windowsPath, secondPath, ErrFileOverlap).Error(), `"` + windowsPath + `" → "` + secondPath + `": ` + ErrFileOverlap.Error()},
		{fmt.Errorf("%q: %w", "tab\there", ErrFileMissing).Error(), "\"tab\there\": " + ErrFileMissing.Error()},
		{fmt.Errorf("%d: %w", 1156, ErrActionMissing).Error(), "1156: " + ErrActionMissing.Error()},
		{`an "unfinished value`, `an "unfinished value`},
		{`can't read 'x'`, `can't read 'x'`},
		{"", ""},
	} {
		if unescaped := Unescape(testCase.diagnostic); unescaped != testCase.literal {
			t.Errorf("✗ literal form of %q: got %q, want %q", testCase.diagnostic, unescaped, testCase.literal)
		}
	}

	if !t.Failed() {
		t.Log("✓ quoted values show their own characters")
	}
}
