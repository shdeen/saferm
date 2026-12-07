//go:build windows

package desktop

// Invariants tested:
//  1. Malformed version: A version text that is not four numbers of ASCII digits separated by periods registers no runtime. Alone it brings the download offer, and it never keeps a valid version in the other location from opening the app.
//  2. Mistyped version: A version value that is not a plain registry string registers no runtime. Alone it brings the download offer, and it never keeps a valid version in the other location from opening the app.
//  3. Version form: A version text registers a runtime exactly when it is four numbers of ASCII digits separated by periods and at least one digit is above zero.

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows/registry"
)

// TestMalformedVersion verifies invariant #1: Malformed version.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// Each malformed version text is written as the machine's version: too few or too many
// numbers, an empty number, letters, signs, spaces, a line break, a suffix, a prefix,
// commas, hexadecimal and exponent forms, and digits outside ASCII. With no user key,
// the process shows the catalog's offer and, once the offer is closed, RequireWebView
// returns false and nil. With sampleVersion registered for the user, RequireWebView
// returns true and nil.
func TestMalformedVersion(t *testing.T) {
	malformedVersions := []string{
		"1.2.3", "1.2.3.4.5", "1..3.4", ".1.2.3", "1.2.3.", "1.2.3.4.", "a.b.c.d", "1.2.3.x", "v131.0.2903.70", "131.0.2903.70-beta",
		" 1.2.3.4", "1.2.3.4 ", "1.2.3.4\n", "-1.0.0.0", "+1.2.3.4", "1,2,3,4", "0x1.0.0.0", "1e3.0.0.0", "１.２.３.４", "١.٢.٣.٤",
	}

	for _, malformedVersion := range malformedVersions {
		t.Run(strconv.Quote(malformedVersion), func(t *testing.T) {
			closeOffer(t, startHelper(t, registeredVersion(t, malformedVersion), registration{}))

			helperReport := startHelper(t, registeredVersion(t, malformedVersion), registeredVersion(t, sampleVersion)).awaitReport()
			if !helperReport.HasRuntime || helperReport.Failure != "" {
				t.Errorf("✗ the malformed machine version kept the user's version from opening the app: %+v", helperReport)
			}

			if !t.Failed() {
				t.Log("✓ the malformed version registers no runtime")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a malformed version brings the offer and hides no valid version")
	}
}

// TestMistypedVersion verifies invariant #2: Mistyped version.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// The machine's version value is written as an expandable string, a string list, and
// binary data that each hold sampleVersion, and as a 32-bit and a 64-bit number. With
// no user key, the process shows the catalog's offer and, once the offer is closed,
// RequireWebView returns false and nil. With sampleVersion registered for the user,
// RequireWebView returns true and nil.
func TestMistypedVersion(t *testing.T) {
	subtests := []struct {
		subtestName string
		valueType   uint32
	}{
		{"expandable string", registry.EXPAND_SZ},
		{"string list", registry.MULTI_SZ},
		{"binary data", registry.BINARY},
		{"32-bit number", registry.DWORD},
		{"64-bit number", registry.QWORD},
	}

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			helper := newHelper(t)
			writeTyped(t, helper.scratchPath+`\machine\SOFTWARE\`+runtimePath, subtest.valueType)
			helper.start()
			closeOffer(t, helper)

			helper = newHelper(t)
			writeTyped(t, helper.scratchPath+`\machine\SOFTWARE\`+runtimePath, subtest.valueType)
			writeRegistration(t, helper.scratchPath+`\user\Software\`+runtimePath, registeredVersion(t, sampleVersion))
			helper.start()

			if helperReport := helper.awaitReport(); !helperReport.HasRuntime || helperReport.Failure != "" {
				t.Errorf("✗ the mistyped machine version kept the user's version from opening the app: %+v", helperReport)
			}

			if !t.Failed() {
				t.Log("✓ the mistyped version registers no runtime")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a mistyped version brings the offer and hides no valid version")
	}
}

// FuzzVersionForm checks invariant #3: Version form.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// For any text, isVersion returns true exactly when the whole text is four numbers of
// ASCII digits separated by three periods and holds at least one digit from 1 to 9.
func FuzzVersionForm(f *testing.F) {
	for _, seedVersion := range []string{sampleVersion, "0.0.0.0", "", "1.2.3", "1.2.3.4.5", "00.00.00.01", "1..2.3", "１.2.3.4", "1.2.3.4\n", "0.0.0.0\x00", "99999999999999999999999.0.0.0"} {
		f.Add(seedVersion)
	}

	versionForm := regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$`)

	f.Fuzz(func(t *testing.T, version string) {
		isRegistered := versionForm.MatchString(version) && strings.ContainsAny(version, "123456789")
		if isVersion(version) != isRegistered {
			t.Errorf("✗ version %q counts as registered: %v", version, !isRegistered)
		}

		if !t.Failed() {
			t.Log("✓ the version text is judged by its form")
		}
	})
}

// closeOffer requires the helper process to show the catalog's offer, closes it, and
// requires RequireWebView to have returned false and nil.
func closeOffer(t *testing.T, helper *helperProcess) {
	t.Helper()

	offer := helper.awaitMessage(0)
	if offerText := readMessage(t, offer); offerText != appstrings.Text("dialog.webViewOffer") {
		t.Errorf("✗ the message is not the catalog's offer: %q", offerText)
	}

	w32.PostMessage(uintptr(offer), w32.WM_CLOSE, 0, 0)

	if helperReport := helper.awaitReport(); helperReport.HasRuntime || helperReport.Failure != "" {
		t.Errorf("✗ the launch did not end without a runtime and without an error: %+v", helperReport)
	}
}

// writeTyped creates the runtime key at the supplied scratch path and writes its version
// value with the supplied registry type. The text types hold sampleVersion, and the
// number types hold its first number.
func writeTyped(t *testing.T, keyPath string, valueType uint32) {
	t.Helper()

	registryKey, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE)
	if err != nil {
		t.Fatalf("💣 create the runtime key %s: %v", keyPath, err)
	}
	defer registryKey.Close()

	switch valueType {
	case registry.EXPAND_SZ:
		err = registryKey.SetExpandStringValue("pv", sampleVersion)
	case registry.MULTI_SZ:
		err = registryKey.SetStringsValue("pv", []string{sampleVersion})
	case registry.BINARY:
		err = registryKey.SetBinaryValue("pv", []byte(sampleVersion))
	case registry.DWORD:
		err = registryKey.SetDWordValue("pv", 131)
	case registry.QWORD:
		err = registryKey.SetQWordValue("pv", 131)
	default:
		t.Fatalf("💣 no writer for registry type %d", valueType)
	}

	if err != nil {
		t.Fatalf("💣 write the version at %s: %v", keyPath, err)
	}
}
