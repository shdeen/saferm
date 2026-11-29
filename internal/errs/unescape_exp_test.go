package errs

// Invariants tested:
//  1. Arbitrary quoted values: Any value that a diagnostic quotes is shown with exactly its own bytes, whatever the value holds.

import (
	"fmt"
	"strings"
	"testing"
)

// FuzzUnescape checks invariant #1: Arbitrary quoted values.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// For an arbitrary value and an arbitrary cause that holds no quotation mark,
// the literal form of a diagnostic that quotes the value before the cause is
// the value between quotation marks, followed by the cause. The value may hold
// backslashes, quotation marks, control characters, and bytes that are not
// valid text.
func FuzzUnescape(f *testing.F) {
	for _, value := range []string{`C:\Users\A B\notes.txt`, `a "quoted" name`, "line\nbreak", "\xff\xfe", "", `\\server\share`} {
		f.Add(value, "destination already exists")
	}

	f.Fuzz(func(t *testing.T, value, cause string) {
		if len(value) > 4096 || len(cause) > 4096 || strings.Contains(cause, `"`) {
			return
		}

		diagnostic := fmt.Sprintf("%q: %s", value, cause)
		if unescaped := Unescape(diagnostic); unescaped != `"`+value+`": `+cause {
			t.Errorf("✗ literal form of %q: %q", diagnostic, unescaped)
		}

		if !t.Failed() {
			t.Log("✓ the quoted value keeps its own bytes")
		}
	})
}
