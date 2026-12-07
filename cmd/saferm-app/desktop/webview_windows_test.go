package desktop

// Invariants tested:
//  1. Registered runtime: A WebView2 Runtime version above 0.0.0.0 that is registered for the machine or for the current user lets the desktop app open and shows no message, whatever the other location holds.
//  2. Download offer: With no such version in either location, a native message offers Microsoft's download with the catalog's text and with OK and Cancel, of which Cancel is the default.
//  3. Declined offer: Cancel, the default button, Escape, and closing the offer each end the launch without an error and without an attempt to open the download.
//  4. Unopened browser: When OK is chosen and Windows cannot open the browser, a native message shows the download address and the launch ends with the download error.
//  5. Unreadable registration: When no location holds such a version and one of them cannot be read, a native message names the unreadable key in place of the offer, and the launch ends with the read error and its Windows cause.
//  6. Unshown message: When Windows cannot show a native message, the launch ends with the message error, joined to the read error when a registration could not be read.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/google/uuid"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Fixtures of the WebView2 tests.
//   - registryVariable: environment variable that turns this test binary into a helper process and names its scratch registry path
//   - probeVariable: environment variable that makes the helper process open probeAddress instead of calling RequireWebView
//   - desktopVariable: environment variable that makes the helper process refuse its own native messages before calling RequireWebView
//   - probeAddress: HTTPS address that the helper process opens to prove that Windows cannot open a browser from the scratch registry
//   - runtimePath: path of the Evergreen WebView2 Runtime's registration below the machine's SOFTWARE key and the user's Software key
//   - officialAddress: Microsoft's address for the Evergreen Bootstrapper
//   - sampleVersion: a runtime version above 0.0.0.0
//   - helperLimit: longest life of one helper process
//   - textControl: control ID of a native message's text
//   - buttonQuery: dialog message that asks for the default button's ID
//   - desktopCreate: desktop access right to create windows, which creating a desktop requires
//   - desktopRead: desktop access right to read objects, which does not allow creating windows
const (
	registryVariable = "SAFERM_TEST_WEBVIEW_REGISTRY"
	probeVariable    = "SAFERM_TEST_WEBVIEW_PROBE"
	desktopVariable  = "SAFERM_TEST_WEBVIEW_DESKTOP"
	probeAddress     = "https://saferm.invalid/"
	runtimePath      = `Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	officialAddress  = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
	sampleVersion    = "131.0.2903.70"
	helperLimit      = 30 * time.Second
	textControl      = 0xFFFF
	buttonQuery      = 0x0400
	desktopCreate    = 0x0002
	desktopRead      = 0x0001
)

// TestRegisteredRuntime verifies invariant #1: Registered runtime.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With a version above 0.0.0.0 registered for the machine, for the user, or for both,
// RequireWebView returns true and nil and the process ends without showing a message.
// The other location may have no key, a key without a version, an empty version, the
// version 0.0.0.0, or a key whose values cannot be read.
func TestRegisteredRuntime(t *testing.T) {
	subtests := []struct {
		subtestName string
		machine     registration
		user        registration
	}{
		{"machine alone", registeredVersion(t, sampleVersion), registration{}},
		{"user alone", registration{}, registeredVersion(t, sampleVersion)},
		{"machine and user", registeredVersion(t, sampleVersion), registeredVersion(t, sampleVersion)},
		{"machine beside a user key without a version", registeredVersion(t, sampleVersion), registration{hasKey: true}},
		{"machine beside an empty user version", registeredVersion(t, sampleVersion), registeredVersion(t, "")},
		{"machine beside a zero user version", registeredVersion(t, sampleVersion), registeredVersion(t, "0.0.0.0")},
		{"user beside a machine key without a version", registration{hasKey: true}, registeredVersion(t, sampleVersion)},
		{"user beside an empty machine version", registeredVersion(t, ""), registeredVersion(t, sampleVersion)},
		{"user beside a zero machine version", registeredVersion(t, "0.0.0.0"), registeredVersion(t, sampleVersion)},
		{"machine beside an unreadable user key", registeredVersion(t, sampleVersion), deniedRegistration(t)},
		{"user beside an unreadable machine key", deniedRegistration(t), registeredVersion(t, sampleVersion)},
	}

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			helperReport := startHelper(t, subtest.machine, subtest.user).awaitReport()
			if !helperReport.HasRuntime || helperReport.Failure != "" {
				t.Errorf("✗ a registered runtime did not open the app: %+v", helperReport)
			}

			if !t.Failed() {
				t.Log("✓ the registered runtime opens the app without a message")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a version above 0.0.0.0 in either location opens the app")
	}
}

// TestDownloadOffer verifies invariant #2: Download offer.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With no key, a key without a version, an empty version, or the version 0.0.0.0 in
// both locations, in any pairing, the process shows one visible native message. Its text
// is the catalog's offer, it has an OK button and a Cancel button, and Cancel is its
// default button.
func TestDownloadOffer(t *testing.T) {
	subtests := []struct {
		subtestName string
		machine     registration
		user        registration
	}{
		{"no key in either location", registration{}, registration{}},
		{"keys without a version", registration{hasKey: true}, registration{hasKey: true}},
		{"empty versions", registeredVersion(t, ""), registeredVersion(t, "")},
		{"zero versions", registeredVersion(t, "0.0.0.0"), registeredVersion(t, "0.0.0.0")},
		{"zero machine version and no user key", registeredVersion(t, "0.0.0.0"), registration{}},
		{"no machine key and an empty user version", registration{}, registeredVersion(t, "")},
	}

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			helper := startHelper(t, subtest.machine, subtest.user)

			offer := helper.awaitMessage(0)
			if offerText := readMessage(t, offer); offerText != appstrings.Text("dialog.webViewOffer") {
				t.Errorf("✗ the message is not the catalog's offer: %q", offerText)
			}

			if w32.GetDlgItem(uintptr(offer), w32.IDOK) == 0 || w32.GetDlgItem(uintptr(offer), w32.IDCANCEL) == 0 {
				t.Error("✗ the offer lacks an OK button or a Cancel button")
			}

			if defaultID := w32.SendMessage(uintptr(offer), buttonQuery, 0, 0); defaultID&0xFFFF != w32.IDCANCEL {
				t.Errorf("✗ Cancel is not the default button: %#x", defaultID)
			}

			w32.PostMessage(uintptr(offer), w32.WM_CLOSE, 0, 0)
			helper.awaitReport()

			if !t.Failed() {
				t.Log("✓ the offer has the catalog's text, OK, and a default Cancel")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a missing runtime is offered for download before the window opens")
	}
}

// TestDeclinedOffer verifies invariant #3: Declined offer.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With no runtime registered, choosing Cancel, pressing Enter on the default button,
// pressing Escape, and closing the offer each make RequireWebView return false and nil.
// The process then ends without a second message, which an attempt to open the download
// from the scratch registry would show.
func TestDeclinedOffer(t *testing.T) {
	declines := []struct {
		subtestName      string
		windowMessage    uint32
		messageParameter uintptr
	}{
		{"Cancel", w32.WM_COMMAND, w32.IDCANCEL},
		{"Enter on the default button", w32.WM_KEYDOWN, w32.VK_RETURN},
		{"Escape", w32.WM_KEYDOWN, w32.VK_ESCAPE},
		{"closing the offer", w32.WM_CLOSE, 0},
	}

	for _, decline := range declines {
		t.Run(decline.subtestName, func(t *testing.T) {
			helper := startHelper(t, registration{}, registration{})
			w32.PostMessage(uintptr(helper.awaitMessage(0)), decline.windowMessage, decline.messageParameter, 0)

			helperReport := helper.awaitReport()
			if helperReport.HasRuntime || helperReport.Failure != "" {
				t.Errorf("✗ a declined offer did not end the launch quietly: %+v", helperReport)
			}

			if !t.Failed() {
				t.Log("✓ the declined offer ends the launch")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ declining the offer ends the launch without opening the download")
	}
}

// TestUnopenedBrowser verifies invariant #4: Unopened browser.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Windows cannot open an HTTPS address from the scratch registry, which a helper process
// first proves with ShellExecute itself. With no runtime registered, choosing OK then
// replaces the offer with a second native message whose text is the catalog's address
// message holding Microsoft's bootstrapper address. After that message is dismissed,
// RequireWebView returns false and an error that is ErrWebViewDownload.
func TestUnopenedBrowser(t *testing.T) {
	probeReport := startProbe(t).awaitReport()
	if probeReport.Failure == "" {
		t.Fatal("💣 Windows opened an address from the scratch registry, so a failed browser cannot be tested here")
	}

	helper := startHelper(t, registration{}, registration{})
	offer := helper.awaitMessage(0)
	w32.PostMessage(uintptr(offer), w32.WM_COMMAND, w32.IDOK, 0)

	notice := helper.awaitMessage(offer)
	if noticeText := readMessage(t, notice); noticeText != fmt.Sprintf(appstrings.Text("dialog.webViewAddress"), officialAddress) {
		t.Errorf("✗ the second message is not the catalog's address message with Microsoft's address: %q", noticeText)
	}

	w32.PostMessage(uintptr(notice), w32.WM_KEYDOWN, w32.VK_RETURN, 0)

	helperReport := helper.awaitReport()
	if helperReport.HasRuntime || !helperReport.IsDownload {
		t.Errorf("✗ the launch did not end with the download error: %+v", helperReport)
	}

	if !t.Failed() {
		t.Log("✓ an unopened browser shows the download address and ends the launch with the download error")
	}
}

// TestUnreadableRegistration verifies invariant #5: Unreadable registration.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// One location's key denies reading its values and the other holds no version above
// 0.0.0.0. The process shows one native message that is not the offer: it begins with
// the catalog's read message and names the denied key by its registry root and key name.
// After that message is dismissed, RequireWebView returns false and an error that is
// both ErrWebViewRead and the Windows access-denied error.
func TestUnreadableRegistration(t *testing.T) {
	subtests := []struct {
		subtestName string
		machine     registration
		user        registration
		rootName    string
	}{
		{"unreadable machine key and no user key", deniedRegistration(t), registration{}, "HKEY_LOCAL_MACHINE"},
		{"unreadable user key and no machine key", registration{}, deniedRegistration(t), "HKEY_CURRENT_USER"},
		{"unreadable machine key and a zero user version", deniedRegistration(t), registeredVersion(t, "0.0.0.0"), "HKEY_LOCAL_MACHINE"},
	}

	readMessageStart, _, _ := strings.Cut(appstrings.Text("dialog.webViewRead"), "%s")

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			helper := startHelper(t, subtest.machine, subtest.user)

			notice := helper.awaitMessage(0)

			noticeText := readMessage(t, notice)
			if !strings.HasPrefix(noticeText, readMessageStart) || noticeText == appstrings.Text("dialog.webViewOffer") {
				t.Errorf("✗ the message is not the catalog's read message: %q", noticeText)
			}

			if !strings.Contains(noticeText, subtest.rootName) || !strings.Contains(noticeText, `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`) {
				t.Errorf("✗ the message does not name the unreadable key: %q", noticeText)
			}

			w32.PostMessage(uintptr(notice), w32.WM_KEYDOWN, w32.VK_RETURN, 0)

			helperReport := helper.awaitReport()
			if helperReport.HasRuntime || !helperReport.IsRead || !helperReport.IsDenied {
				t.Errorf("✗ the launch did not end with the read error and its cause: %+v", helperReport)
			}

			if !t.Failed() {
				t.Log("✓ the unreadable key is reported in place of the offer")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ an unreadable registration is reported as a read error, not as a missing runtime")
	}
}

// TestUnshownMessage verifies invariant #6: Unshown message.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The helper process moves its thread to a desktop on which it may not create windows,
// so Windows refuses every native message. With no runtime registered, RequireWebView
// returns false and an error that is ErrMessageShow and not ErrWebViewRead. With an
// unreadable machine key and no user key, it returns false and an error that is both
// ErrMessageShow and ErrWebViewRead. The process ends by itself in both cases.
func TestUnshownMessage(t *testing.T) {
	subtests := []struct {
		subtestName string
		machine     registration
		isRead      bool
	}{
		{"refused offer", registration{}, false},
		{"refused read message", deniedRegistration(t), true},
	}

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			helper := newHelper(t)
			writeRegistration(t, helper.scratchPath+`\machine\SOFTWARE\`+runtimePath, subtest.machine)
			helper.command.Env = append(helper.command.Env, desktopVariable+"=1")
			helper.start()

			helperReport := helper.awaitReport()
			if helperReport.HasRuntime || !helperReport.IsUnshown || helperReport.IsRead != subtest.isRead {
				t.Errorf("✗ the launch did not end with the message error: %+v", helperReport)
			}

			if !t.Failed() {
				t.Log("✓ the refused message ends the launch with the message error")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ a message that Windows cannot show ends the launch with the message error")
	}
}

// TestMain runs the package's tests. A copy of this test binary named notifierName is
// the stand-in SafeRM Notify of the setup tests: it records its start and exits. When
// setupVariable is set, the process is a helper process of the setup tests: it reports
// one Setup call and exits. When registryVariable is set, the process is a helper
// process of the WebView2 tests: it reports one runtime check and exits.
func TestMain(m *testing.M) {
	if strings.EqualFold(filepath.Base(os.Args[0]), notifierName) {
		os.Exit(recordStart())
	}

	if scratchPath := os.Getenv(setupVariable); scratchPath != "" {
		os.Exit(reportSetup(scratchPath))
	}

	if scratchPath := os.Getenv(registryVariable); scratchPath != "" {
		os.Exit(reportRuntime(scratchPath))
	}

	os.Exit(m.Run())
}

// registration describes what a test writes for the runtime in the machine's registry
// location or in the user's.
//   - hasKey: whether the runtime's key exists
//   - valueType: registry type of the version value; registry.NONE writes no value
//   - version: text of the version value
//   - isDenied: whether the key denies reading its values
type registration struct {
	hasKey    bool
	valueType uint32
	version   string
	isDenied  bool
}

// registeredVersion returns a registration whose key holds the supplied version text.
func registeredVersion(t *testing.T, version string) registration {
	t.Helper()

	return registration{hasKey: true, valueType: registry.SZ, version: version}
}

// deniedRegistration returns a registration whose key holds sampleVersion and denies
// reading it.
func deniedRegistration(t *testing.T) registration {
	t.Helper()

	return registration{hasKey: true, valueType: registry.SZ, version: sampleVersion, isDenied: true}
}

// runtimeReport is what a helper process prints when it ends.
//   - HasRuntime: the boolean that RequireWebView returned
//   - Failure: text of the returned error, or of the probe's ShellExecute error; empty for none
//   - IsRead: whether the error is ErrWebViewRead
//   - IsDownload: whether the error is ErrWebViewDownload
//   - IsUnshown: whether the error is ErrMessageShow
//   - IsDenied: whether the error is the Windows access-denied error
type runtimeReport struct {
	HasRuntime bool   `json:"hasRuntime"`
	Failure    string `json:"failure"`
	IsRead     bool   `json:"isRead"`
	IsDownload bool   `json:"isDownload"`
	IsUnshown  bool   `json:"isUnshown"`
	IsDenied   bool   `json:"isDenied"`
}

// helperProcess is one helper process that reads its registry from a scratch path.
//   - test: the test that started the process
//   - scratchPath: path of the scratch registry key below the current user's root
//   - command: the helper process
//   - output: what the helper process printed
type helperProcess struct {
	test        *testing.T
	scratchPath string
	command     *exec.Cmd
	output      *bytes.Buffer
}

// awaitMessage waits until the helper process shows a visible native message other than
// the previous one, and returns it. When the process ends or helperLimit passes first,
// it records a failed assertion and returns zero.
func (helper *helperProcess) awaitMessage(previous windows.HWND) windows.HWND {
	helper.test.Helper()

	findWindow := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	dialogClass := windows.StringToUTF16Ptr("#32770")

	helperHandle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(helper.command.Process.Pid)) //nolint:gosec // G115: a process ID is never negative and fits in 32 bits.
	if err != nil {
		helper.test.Fatalf("💣 open the helper process: %v", err)
	}
	defer windows.CloseHandle(helperHandle)

	for deadline := time.Now().Add(helperLimit); time.Now().Before(deadline); {
		for window := uintptr(0); ; {
			// #nosec G103 -- The UTF-16 class name remains alive for this synchronous OS call.
			window, _, _ = findWindow.Call(0, window, uintptr(unsafe.Pointer(dialogClass)), 0)
			if window == 0 {
				break
			}

			var ownerID uint32

			// A window that closed after it was found has no owner to read.
			if _, err = windows.GetWindowThreadProcessId(windows.HWND(window), &ownerID); err != nil {
				continue
			}

			if int(ownerID) == helper.command.Process.Pid && windows.HWND(window) != previous && windows.IsWindowVisible(windows.HWND(window)) {
				return windows.HWND(window)
			}
		}

		if waitStatus, _ := windows.WaitForSingleObject(helperHandle, 20); waitStatus == windows.WAIT_OBJECT_0 {
			break
		}
	}

	helper.test.Errorf("✗ the helper process showed no message; it printed: %s", helper.output)

	return 0
}

// awaitReport waits for the helper process to end and returns its report. A process that
// fails, or that helperLimit ends, is a failed assertion.
func (helper *helperProcess) awaitReport() runtimeReport {
	helper.test.Helper()

	var helperReport runtimeReport

	helper.finish(&helperReport)

	return helperReport
}

// finish waits for the helper process to end and decodes what it printed into the
// supplied report. A process that fails, that helperLimit ends, or that prints no
// report is a failed assertion.
func (helper *helperProcess) finish(helperReport any) {
	helper.test.Helper()

	if err := helper.command.Wait(); err != nil {
		helper.test.Errorf("✗ the helper process did not end by itself: %v; it printed: %s", err, helper.output)
	}

	if err := json.Unmarshal(helper.output.Bytes(), helperReport); err != nil {
		helper.test.Errorf("✗ the helper process printed no report: %v: %s", err, helper.output)
	}
}

// removeScratch deletes the scratch registry key, after restoring access to its runtime
// keys.
func (helper *helperProcess) removeScratch() {
	helper.test.Helper()

	deleteTree := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegDeleteTreeW")

	for _, keyPath := range []string{`\machine\SOFTWARE\` + runtimePath, `\user\Software\` + runtimePath} {
		if deniedKey, err := registry.OpenKey(registry.CURRENT_USER, helper.scratchPath+keyPath, windows.WRITE_DAC); err == nil {
			setAccess(helper.test, deniedKey, "D:(A;;KA;;;WD)")

			if err = deniedKey.Close(); err != nil {
				helper.test.Errorf("✗ close the runtime key %s: %v", keyPath, err)
			}
		}
	}

	scratchPointer := windows.StringToUTF16Ptr(helper.scratchPath)
	// #nosec G103 -- The UTF-16 path remains alive for this synchronous OS call.
	if deleteStatus, _, _ := deleteTree.Call(uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(scratchPointer))); deleteStatus != 0 {
		helper.test.Errorf("✗ delete the scratch registry key %s: %v", helper.scratchPath, syscall.Errno(deleteStatus))
	}
}

// start starts the prepared helper process.
func (helper *helperProcess) start() {
	helper.test.Helper()

	if err := helper.command.Start(); err != nil {
		helper.test.Fatalf("💣 start the helper process: %v", err)
	}
}

// startHelper writes the two registrations to a new scratch registry key and starts a
// helper process that calls RequireWebView against it.
func startHelper(t *testing.T, machine, user registration) *helperProcess {
	t.Helper()

	helper := newHelper(t)
	writeRegistration(t, helper.scratchPath+`\machine\SOFTWARE\`+runtimePath, machine)
	writeRegistration(t, helper.scratchPath+`\user\Software\`+runtimePath, user)
	helper.start()

	return helper
}

// startProbe starts a helper process that opens probeAddress from an empty scratch
// registry key and reports the ShellExecute error.
func startProbe(t *testing.T) *helperProcess {
	t.Helper()

	helper := newHelper(t)
	helper.command.Env = append(helper.command.Env, probeVariable+"=1")
	helper.start()

	return helper
}

// newHelper creates a scratch registry key with the machine, user, and classes keys
// that a helper process reads in place of the real registry roots, and prepares that
// process without starting it. The classes key names a program that does not exist as
// the HTTPS handler. The key is deleted when the test ends.
func newHelper(t *testing.T) *helperProcess {
	t.Helper()

	lifetime, cancelLifetime := context.WithTimeout(context.Background(), helperLimit)
	t.Cleanup(cancelLifetime)

	helper := &helperProcess{test: t, scratchPath: `Software\SafeRM-Test-` + uuid.NewString(), output: &bytes.Buffer{}}
	t.Cleanup(helper.removeScratch)

	for _, keyName := range []string{`\machine`, `\user`, `\classes\https\shell\open\command`} {
		scratchKey, _, err := registry.CreateKey(registry.CURRENT_USER, helper.scratchPath+keyName, registry.ALL_ACCESS)
		if err != nil {
			t.Fatalf("💣 create the scratch registry key %s: %v", keyName, err)
		}

		if strings.HasSuffix(keyName, "command") {
			err = scratchKey.SetStringValue("", `"C:\saferm-test-absent\browser.exe" "%1"`)
		}

		if err = errors.Join(err, scratchKey.Close()); err != nil {
			t.Fatalf("💣 write the scratch registry key %s: %v", keyName, err)
		}
	}

	helper.command = exec.CommandContext(lifetime, os.Args[0]) //nolint:gosec // G204: the helper process is this test binary.
	helper.command.Env = append(os.Environ(), registryVariable+"="+helper.scratchPath)
	helper.command.Stdout = helper.output
	helper.command.Stderr = helper.output

	return helper
}

// writeRegistration creates the runtime key at the supplied scratch path as the
// registration describes. For a denied registration, it proves that a new read of the
// key is refused.
func writeRegistration(t *testing.T, keyPath string, written registration) {
	t.Helper()

	if !written.hasKey {
		return
	}

	registryKey, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.ALL_ACCESS)
	if err != nil {
		t.Fatalf("💣 create the runtime key %s: %v", keyPath, err)
	}
	defer registryKey.Close()

	if written.valueType == registry.SZ {
		if err = registryKey.SetStringValue("pv", written.version); err != nil {
			t.Fatalf("💣 write the version at %s: %v", keyPath, err)
		}
	}

	if !written.isDenied {
		return
	}

	setAccess(t, registryKey, "D:P(D;;0x0001;;;WD)(A;;KA;;;WD)")

	if _, err = registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("💣 the runtime key %s still allows reading its values: %v", keyPath, err)
	}
}

// setAccess replaces the key's access list with the one in the supplied security
// descriptor text.
func setAccess(t *testing.T, securedKey registry.Key, descriptorText string) {
	t.Helper()

	descriptor, err := windows.SecurityDescriptorFromString(descriptorText)
	if err != nil {
		t.Fatalf("💣 parse the security descriptor %s: %v", descriptorText, err)
	}

	accessList, _, err := descriptor.DACL()
	if err != nil {
		t.Fatalf("💣 read the access list of %s: %v", descriptorText, err)
	}

	err = windows.SetSecurityInfo(windows.Handle(securedKey), windows.SE_REGISTRY_KEY, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, accessList, nil)
	if err != nil {
		t.Fatalf("💣 set the access list %s: %v", descriptorText, err)
	}
}

// readMessage returns the text of a native message, or an empty string for no message.
func readMessage(t *testing.T, message windows.HWND) string {
	t.Helper()

	textBuffer := make([]uint16, 2048)
	readText := windows.NewLazySystemDLL("user32.dll").NewProc("GetDlgItemTextW")
	// #nosec G103 -- The buffer remains alive for this synchronous OS call, which is bounded by its length.
	if textLength, _, _ := readText.Call(uintptr(message), textControl, uintptr(unsafe.Pointer(&textBuffer[0])), uintptr(len(textBuffer))); textLength == 0 {
		return ""
	}

	return windows.UTF16ToString(textBuffer)
}

// reportRuntime is the helper process. It reads the machine, class, and user registry
// roots from the scratch path and reports one runtime check on a thread of its own. When
// desktopVariable is set, that thread may show no native message. It returns the
// process's exit status.
func reportRuntime(scratchPath string) int {
	var readDesktop uintptr

	if os.Getenv(desktopVariable) != "" {
		var err error
		if readDesktop, err = createDesktop(); err != nil {
			fmt.Fprintln(os.Stderr, err)

			return 2
		}
	}

	if err := redirectRegistry(scratchPath); err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 2
	}

	exitStatus := make(chan int)

	go printReport(readDesktop, exitStatus)

	return <-exitStatus
}

// createDesktop creates a desktop and returns a second handle to it that carries
// desktopRead alone. A thread that moves to the desktop through that handle may create
// no window there, so Windows refuses every native message that the thread shows.
func createDesktop() (uintptr, error) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	desktopName := windows.StringToUTF16Ptr("saferm-test-" + uuid.NewString())

	// #nosec G103 -- The UTF-16 name remains alive for this synchronous OS call.
	createdDesktop, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(desktopName)), 0, 0, 0, desktopCreate, 0)
	if createdDesktop == 0 {
		return 0, err
	}

	// #nosec G103 -- The UTF-16 name remains alive for this synchronous OS call.
	readDesktop, _, err := user32.NewProc("OpenDesktopW").Call(uintptr(unsafe.Pointer(desktopName)), 0, 0, desktopRead)
	if readDesktop == 0 {
		return 0, err
	}

	return readDesktop, nil
}

// redirectRegistry makes the process read the machine, class, and user registry roots
// from the keys of those names below the scratch path.
func redirectRegistry(scratchPath string) error {
	redirect := windows.NewLazySystemDLL("advapi32.dll").NewProc("RegOverridePredefKey")
	rootKeys := []registry.Key{registry.LOCAL_MACHINE, registry.CLASSES_ROOT, registry.CURRENT_USER}
	scratchKeys := make([]registry.Key, len(rootKeys))

	// Every scratch key is opened before the user's root, which holds them, is redirected.
	for rootIndex, keyName := range []string{`\machine`, `\classes`, `\user`} {
		scratchKey, err := registry.OpenKey(registry.CURRENT_USER, scratchPath+keyName, registry.ALL_ACCESS)
		if err != nil {
			return err
		}

		scratchKeys[rootIndex] = scratchKey
	}

	for rootIndex, rootKey := range rootKeys {
		// A predefined key is the sign-extended form of its 32-bit value.
		if redirectStatus, _, _ := redirect.Call(uintptr(int32(uint32(rootKey))), uintptr(scratchKeys[rootIndex])); redirectStatus != 0 { //nolint:gosec // The conversions keep the low 32 bits on purpose and extend their sign.
			return syscall.Errno(redirectStatus)
		}
	}

	return nil
}

// printReport calls RequireWebView, or opens probeAddress when probeVariable is set, and
// prints the outcome as a runtimeReport. It first moves its thread to the supplied
// desktop, unless that is zero. It sends the process's exit status.
func printReport(readDesktop uintptr, exitStatus chan<- int) {
	// The thread that moves to the desktop is the one that shows the messages.
	runtime.LockOSThread()

	if err := enterDesktop(readDesktop); err != nil {
		fmt.Fprintln(os.Stderr, err)

		exitStatus <- 2

		return
	}

	var (
		helperReport runtimeReport
		err          error
	)

	if os.Getenv(probeVariable) != "" {
		err = windows.ShellExecute(0, nil, windows.StringToUTF16Ptr(probeAddress), nil, nil, windows.SW_SHOWNORMAL)
	} else {
		helperReport.HasRuntime, err = RequireWebView()
	}

	if err != nil {
		helperReport.Failure = err.Error()
		helperReport.IsRead = errors.Is(err, errs.ErrWebViewRead)
		helperReport.IsDownload = errors.Is(err, errs.ErrWebViewDownload)
		helperReport.IsUnshown = errors.Is(err, errs.ErrMessageShow)
		helperReport.IsDenied = errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}

	if err = json.NewEncoder(os.Stdout).Encode(helperReport); err != nil {
		fmt.Fprintln(os.Stderr, err)

		exitStatus <- 2

		return
	}

	exitStatus <- 0
}

// enterDesktop moves the calling thread to the desktop of the supplied handle, unless
// the handle is zero. The thread must stay locked to its goroutine.
func enterDesktop(readDesktop uintptr) error {
	if readDesktop == 0 {
		return nil
	}

	if isMoved, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("SetThreadDesktop").Call(readDesktop); isMoved == 0 {
		return err
	}

	return nil
}
