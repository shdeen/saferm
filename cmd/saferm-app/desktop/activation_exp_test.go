package desktop

// Invariants tested:
//  1. Review IDs: Only a positive whole number after --review names an action to show.
//  2. Diagnostic text: Any diagnostic survives the launch arguments unchanged.

import (
	"strconv"
	"testing"

	"github.com/shdeen/saferm/internal/saferm"
)

// FuzzReviewID checks invariant #1: Review IDs.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// For any text given as the value of --review, the command line names an
// action exactly when the text is a decimal whole number above zero, and the
// named ID is then that number.
func FuzzReviewID(f *testing.F) {
	for _, argument := range []string{"42", "0", "-1", "", "9223372036854775808", "../../private", "+7", "0x10", " 5"} {
		f.Add(argument)
	}

	f.Fuzz(checkReviewID)
}

// FuzzDiagnosticText checks invariant #2: Diagnostic text.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// For any diagnostic that is not empty, the arguments built for an activation
// that holds it are read back with the same ID and the same diagnostic.
func FuzzDiagnosticText(f *testing.F) {
	for _, diagnostic := range []string{"changed", "--review 3", "-x", "a \"quoted\" path\nsecond line", "=", "\x00", "C:\\Users\\me\\a b"} {
		f.Add(diagnostic)
	}

	f.Fuzz(checkDiagnosticText)
}

// checkReviewID checks that a positive decimal ID selects its action and that an
// invalid ID produces an empty activation.
func checkReviewID(t *testing.T, argument string) {
	t.Helper()

	activation := ParseActivation([]string{"saferm-app", "--review", argument})

	parsedID, parseErr := strconv.ParseInt(argument, 10, 64)
	if parseErr != nil || parsedID <= 0 {
		if activation.ID != 0 {
			t.Errorf("✗ %q names action %d", argument, activation.ID)
		}
	} else if activation.ID != parsedID {
		t.Errorf("✗ %q names action %d instead of %d", argument, activation.ID, parsedID)
	}

	if !t.Failed() {
		t.Log("✓ the review ID is a positive whole number or nothing")
	}
}

// checkDiagnosticText checks that formatting and parsing a launch with the given
// nonempty diagnostic preserves its action ID and failure message.
func checkDiagnosticText(t *testing.T, diagnostic string) {
	t.Helper()

	if diagnostic == "" {
		return
	}

	activation := Activation{ID: 7, Failure: diagnostic, Result: saferm.Result{Problems: []string{diagnostic}}}

	arguments, err := activation.formatArguments()
	if err != nil {
		t.Errorf("✗ no arguments for %q: %v", diagnostic, err)

		return
	}

	readBack := ParseActivation(append([]string{"saferm-app"}, arguments...))
	if readBack.ID != 7 || readBack.Failure != diagnostic {
		t.Errorf("✗ %q is read back as %+v", diagnostic, readBack)
	}

	if !t.Failed() {
		t.Log("✓ the diagnostic survives its launch arguments")
	}
}
