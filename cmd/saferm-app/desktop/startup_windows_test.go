package desktop

// Invariants tested:
//  1. Consent question: With no setup marker, no Run value for SafeRM Notify, and SafeRM Notify beside the GUI, setup shows one native question owned by the supplied window. It carries the catalog's question with Yes and No, and Yes is its default. While it is open, nothing is registered, recorded, or started.
//  2. Accepted consent: Yes registers SafeRM Notify's quoted path in the user's Run key, starts SafeRM Notify from that path, and records that path as completed setup.
//  3. Declined consent: No records the refusal and registers and starts nothing. Later setups ask nothing and change nothing.
//  4. Interrupted consent: A setup that ends before an answer leaves nothing registered, recorded, or started, and the next setup asks again.
//  5. Prior setup: A recorded path, a recorded refusal, or an existing Run value makes setup ask nothing, register nothing, and start nothing. An existing Run value keeps its data.
//  6. Failed launch: When SafeRM Notify cannot start after Yes, setup removes the Run value that it wrote, keeps the Run values of other programs, records nothing, and returns the setup error. The next setup asks again and can complete.
//  7. Unshown question: When Windows cannot show the question, setup returns the setup error and the message error and leaves nothing registered, recorded, or started.
//  8. Unwritable Run key: When the Run key can be read but not written, setup still asks. No records the refusal, and Yes returns the setup error and leaves nothing registered, recorded, or started.
//  9. Ownerless question: When no window can own the question, setup asks nothing, returns the setup error and the message error, and leaves nothing registered, recorded, or started.
//  10. Registration during the question: A Run value for SafeRM Notify that appears while the question is open keeps its data after Yes. Setup starts nothing and records the notifier's path as completed setup.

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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Fixtures of the setup tests.
//   - setupVariable: environment variable that turns this test binary into a setup helper process and names its scratch registry path
//   - homeVariable: environment variable that names the setup helper's home directory
//   - guiVariable: environment variable that names the GUI executable that the setup helper passes to Setup
//   - startVariable: environment variable that names the file in which the stand-in SafeRM Notify records its start
//   - ownerlessVariable: environment variable that makes the setup helper supply no window as the question's owner
//   - notifierName: file name of SafeRM Notify, which makes a copy of this test binary the stand-in SafeRM Notify
//   - runPath: path of the user's Run key below the user's root
//   - refusalRecord: what the marker holds after No
//   - ownerTitle: title of the window that the setup helper supplies as the question's owner
//   - otherValue: name of a Run value that belongs to another program
//   - earlierCommand: data of a Run value that an earlier setup wrote for SafeRM Notify in another place
//   - settleTime: how long a check waits for an effect that must not happen
//   - pollInterval: pause between two reads of the stand-in's record
const (
	setupVariable     = "SAFERM_TEST_SETUP_REGISTRY"
	homeVariable      = "SAFERM_TEST_SETUP_HOME"
	guiVariable       = "SAFERM_TEST_SETUP_GUI"
	startVariable     = "SAFERM_TEST_SETUP_START"
	ownerlessVariable = "SAFERM_TEST_SETUP_OWNERLESS"
	notifierName      = "saferm-notify.exe"
	runPath           = `\user\Software\Microsoft\Windows\CurrentVersion\Run`
	refusalRecord     = "declined"
	ownerTitle        = "SafeRM setup test owner"
	otherValue        = "SafeRM Test Other Program"
	earlierCommand    = `"C:\Earlier SafeRM\saferm-notify.exe"`
	settleTime        = time.Second
	pollInterval      = 20 * time.Millisecond
)

// TestConsentQuestion verifies invariant #1: Consent question.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A setup helper process with no marker, no Run value, and a stand-in SafeRM Notify
// shows one visible native message. Its owner is the helper's window, its text is the
// catalog's question, it has Yes and No and no Cancel, and Yes is its default button.
// After a second with the message open, the scratch Run key holds no SafeRM Notify value,
// no marker exists, and the stand-in has not started.
func TestConsentQuestion(t *testing.T) {
	fixture := newSetupFixture(t, true)
	helper := fixture.start()

	question := helper.awaitMessage(0)
	if question == 0 {
		return
	}

	fixture.checkQuestion(question)
	fixture.checkNothing("while the question is open")
	w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDNO, 0)
	helper.awaitSetup()

	if !t.Failed() {
		t.Log("✓ setup asks first and does nothing while the question is open")
	}
}

// TestAcceptedConsent verifies invariant #2: Accepted consent.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With SafeRM Notify in a directory whose name contains a space, Yes makes Setup return
// nil. The Run value holds the notifier's path between quotation marks, the stand-in
// starts from that path, and the marker holds the path.
func TestAcceptedConsent(t *testing.T) {
	fixture := newSetupFixture(t, true)
	helper := fixture.start()

	question := helper.awaitMessage(0)
	if question == 0 {
		return
	}

	w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDYES, 0)

	if setupReport := helper.awaitSetup(); setupReport.Failure != "" {
		t.Errorf("✗ accepted setup failed: %+v", setupReport)
	}

	fixture.checkCompleted()

	if !t.Failed() {
		t.Log("✓ Yes registers, starts, and records SafeRM Notify from its quoted path")
	}
}

// TestDeclinedConsent verifies invariant #3: Declined consent.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// No makes Setup return nil with the marker holding the refusal, no Run value, and no
// start. A second setup helper then ends by itself without a message, returns nil, and
// leaves the marker, the Run key, and the stand-in as they were.
func TestDeclinedConsent(t *testing.T) {
	fixture := newSetupFixture(t, true)
	helper := fixture.start()

	question := helper.awaitMessage(0)
	if question == 0 {
		return
	}

	w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDNO, 0)

	if setupReport := helper.awaitSetup(); setupReport.Failure != "" {
		t.Errorf("✗ declined setup failed: %+v", setupReport)
	}

	fixture.checkRefusal("after No")

	if setupReport := fixture.start().awaitSetup(); setupReport.Failure != "" {
		t.Errorf("✗ setup after the refusal failed: %+v", setupReport)
	}

	fixture.checkRefusal("after a later launch")

	if !t.Failed() {
		t.Log("✓ No is recorded, and later launches honor it")
	}
}

// TestInterruptedConsent verifies invariant #4: Interrupted consent.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The setup helper is ended while its question is open. Afterward no Run value, marker,
// or start exists, and a second setup helper shows the question again.
func TestInterruptedConsent(t *testing.T) {
	fixture := newSetupFixture(t, true)
	helper := fixture.start()

	if helper.awaitMessage(0) == 0 {
		return
	}

	if err := helper.command.Process.Kill(); err != nil {
		t.Fatalf("💣 end the setup helper: %v", err)
	}

	_ = helper.command.Wait()

	fixture.checkNothing("after the interrupted question")

	retry := fixture.start()

	if question := retry.awaitMessage(0); question != 0 {
		w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDNO, 0)
		retry.awaitSetup()
	}

	if !t.Failed() {
		t.Log("✓ an unanswered question leaves setup incomplete, and the next launch asks again")
	}
}

// TestPriorSetup verifies invariant #5: Prior setup.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// With a marker holding the notifier's path, with that marker and a Run value, with a
// marker holding the refusal, or with a Run value alone, the setup helper ends by itself
// without a message and Setup returns nil. A Run value that existed keeps its data, an
// absent one stays absent, a marker keeps its contents, and the stand-in does not start.
func TestPriorSetup(t *testing.T) {
	subtests := []struct {
		subtestName    string
		recordsPath    bool
		recordsRefusal bool
		hasRunValue    bool
	}{
		{"recorded path", true, false, false},
		{"recorded path and a Run value", true, false, true},
		{"recorded refusal", false, true, false},
		{"Run value without a record", false, false, true},
	}

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			fixture := newSetupFixture(t, true)

			markerContents := ""

			switch {
			case subtest.recordsPath:
				markerContents = fixture.notifierPath + "\n"
			case subtest.recordsRefusal:
				markerContents = refusalRecord + "\n"
			}

			if markerContents != "" {
				fixture.writeMarker(markerContents)
			}

			if subtest.hasRunValue {
				fixture.writeRun(NotifierID, earlierCommand)
			}

			if setupReport := fixture.start().awaitSetup(); setupReport.Failure != "" {
				t.Errorf("✗ setup after an earlier one failed: %+v", setupReport)
			}

			if runData, hasRunValue := fixture.readRun(NotifierID); hasRunValue != subtest.hasRunValue || (hasRunValue && runData != earlierCommand) {
				t.Errorf("✗ the Run value changed: %q, %t", runData, hasRunValue)
			}

			if storedContents, isMarked := fixture.readMarker(); markerContents != "" && (!isMarked || storedContents != markerContents) {
				t.Errorf("✗ the marker changed: %q, %t", storedContents, isMarked)
			}

			if startedPath := fixture.awaitStart(settleTime); startedPath != "" {
				t.Errorf("✗ setup started SafeRM Notify from %s", startedPath)
			}

			if !t.Failed() {
				t.Log("✓ the earlier setup stands")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ an earlier setup or registration is never asked about again")
	}
}

// TestFailedLaunch verifies invariant #6: Failed launch.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The notifier file is not a program, and the Run key holds another program's value.
// After Yes, Setup returns an error that is ErrNotifierSetup, the Run key holds no SafeRM
// Notify value, the other value keeps its data, and no marker exists. With the stand-in
// installed, a second setup helper asks again, and Yes then completes setup.
func TestFailedLaunch(t *testing.T) {
	fixture := newSetupFixture(t, false)
	fixture.writeRun(otherValue, earlierCommand)

	helper := fixture.start()

	question := helper.awaitMessage(0)
	if question == 0 {
		return
	}

	w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDYES, 0)

	if setupReport := helper.awaitSetup(); setupReport.Failure == "" || !setupReport.IsSetup {
		t.Errorf("✗ a failed launch did not end with the setup error: %+v", setupReport)
	}

	if otherData, hasOther := fixture.readRun(otherValue); !hasOther || otherData != earlierCommand {
		t.Errorf("✗ the other program's Run value changed: %q, %t", otherData, hasOther)
	}

	fixture.checkNothing("after the failed launch")
	fixture.installNotifier(true)

	retry := fixture.start()

	if question = retry.awaitMessage(0); question != 0 {
		w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDYES, 0)

		if setupReport := retry.awaitSetup(); setupReport.Failure != "" {
			t.Errorf("✗ the retried setup failed: %+v", setupReport)
		}

		fixture.checkCompleted()
	}

	if !t.Failed() {
		t.Log("✓ a failed launch is rolled back, and the next launch can complete setup")
	}
}

// TestUnshownQuestion verifies invariant #7: Unshown question.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The thread that calls Setup is on a desktop where it may create no window. Setup
// returns an error that is both ErrNotifierSetup and ErrMessageShow, and no Run value,
// marker, or start exists afterward.
func TestUnshownQuestion(t *testing.T) {
	fixture := newSetupFixture(t, true)

	setupReport := fixture.start(desktopVariable + "=1").awaitSetup()
	if setupReport.Failure == "" || !setupReport.IsSetup || !setupReport.IsUnshown {
		t.Errorf("✗ setup did not end with the message error: %+v", setupReport)
	}

	fixture.checkNothing("after the unshown question")

	if !t.Failed() {
		t.Log("✓ a question that Windows cannot show leaves setup incomplete")
	}
}

// TestUnwritableRun verifies invariant #8: Unwritable Run key.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The scratch Run key can be read but denies setting values, and it holds no SafeRM
// Notify value. The setup helper still shows the question. After No, Setup returns nil,
// the marker holds the refusal, and no Run value or start exists. After Yes, Setup
// returns an error that is ErrNotifierSetup and not ErrMessageShow, and no Run value,
// marker, or start exists afterward.
func TestUnwritableRun(t *testing.T) {
	subtests := []struct {
		subtestName string
		button      uintptr
	}{
		{"No", w32.IDNO},
		{"Yes", w32.IDYES},
	}

	for _, subtest := range subtests {
		t.Run(subtest.subtestName, func(t *testing.T) {
			fixture := newSetupFixture(t, true)
			fixture.denyRunWrites()
			helper := fixture.start()

			question := helper.awaitMessage(0)
			if question == 0 {
				return
			}

			w32.PostMessage(uintptr(question), w32.WM_COMMAND, subtest.button, 0)

			setupReport := helper.awaitSetup()

			if subtest.button == w32.IDNO {
				if setupReport.Failure != "" {
					t.Errorf("✗ No failed with an unwritable Run key: %+v", setupReport)
				}

				fixture.checkRefusal("after No with an unwritable Run key")
			} else {
				if setupReport.Failure == "" || !setupReport.IsSetup || setupReport.IsUnshown {
					t.Errorf("✗ Yes did not end with the setup error: %+v", setupReport)
				}

				fixture.checkNothing("after Yes with an unwritable Run key")
			}

			if !t.Failed() {
				t.Log("✓ the answer is honored as far as an unwritable Run key allows")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ an unwritable Run key still lets the user decline, and Yes leaves setup incomplete")
	}
}

// TestOwnerlessQuestion verifies invariant #9: Ownerless question.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The setup helper supplies no window as the question's owner. It ends by itself without
// a message, Setup returns an error that is both ErrNotifierSetup and ErrMessageShow, and
// no Run value, marker, or start exists afterward.
func TestOwnerlessQuestion(t *testing.T) {
	fixture := newSetupFixture(t, true)

	setupReport := fixture.start(ownerlessVariable + "=1").awaitSetup()
	if setupReport.Failure == "" || !setupReport.IsSetup || !setupReport.IsUnshown {
		t.Errorf("✗ setup without an owner window did not end with the message error: %+v", setupReport)
	}

	fixture.checkNothing("after setup without an owner window")

	if !t.Failed() {
		t.Log("✓ a question without an owner window is not asked, and setup stays incomplete")
	}
}

// TestRegistrationDuringQuestion verifies invariant #10: Registration during the question.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// The scratch Run key holds no SafeRM Notify value when the setup helper asks. While the
// question is open, a SafeRM Notify value with another notifier's path is written. After
// Yes, Setup returns nil, the value keeps the other path, the stand-in does not start, and
// the marker holds the notifier's path.
func TestRegistrationDuringQuestion(t *testing.T) {
	fixture := newSetupFixture(t, true)
	helper := fixture.start()

	question := helper.awaitMessage(0)
	if question == 0 {
		return
	}

	fixture.writeRun(NotifierID, earlierCommand)
	w32.PostMessage(uintptr(question), w32.WM_COMMAND, w32.IDYES, 0)

	if setupReport := helper.awaitSetup(); setupReport.Failure != "" {
		t.Errorf("✗ setup with a Run value written during the question failed: %+v", setupReport)
	}

	if runData, hasRunValue := fixture.readRun(NotifierID); !hasRunValue || runData != earlierCommand {
		t.Errorf("✗ Yes replaced the Run value written during the question: %q, %t", runData, hasRunValue)
	}

	if startedPath := fixture.awaitStart(settleTime); startedPath != "" {
		t.Errorf("✗ Yes started SafeRM Notify from %s", startedPath)
	}

	if markerContents, isMarked := fixture.readMarker(); !isMarked || strings.TrimSpace(markerContents) != fixture.notifierPath {
		t.Errorf("✗ the marker does not hold the notifier path: %q, %t", markerContents, isMarked)
	}

	if !t.Failed() {
		t.Log("✓ a Run value written while the question is open keeps its data after Yes")
	}
}

// setupReport is what a setup helper process prints when it ends.
//   - Failure: text of the error that Setup returned; empty for none
//   - IsSetup: whether the error is ErrNotifierSetup
//   - IsUnshown: whether the error is ErrMessageShow
type setupReport struct {
	Failure   string `json:"failure"`
	IsSetup   bool   `json:"isSetup"`
	IsUnshown bool   `json:"isUnshown"`
}

// setupFixture is the state that the setup helper processes of one test share.
//   - test: the test that owns the fixture
//   - scratchPath: path of the scratch registry key below the current user's root
//   - home: home directory that the helper processes pass to Setup
//   - notifierPath: path of the stand-in SafeRM Notify, beside the GUI executable, in a directory whose name contains a space
//   - startPath: file in which the stand-in records its start
type setupFixture struct {
	test         *testing.T
	scratchPath  string
	home         string
	notifierPath string
	startPath    string
}

// newSetupFixture creates a scratch registry key, a home directory, and an
// installation directory that holds SafeRM Notify: the stand-in when isRunnable is
// true, and a file that is not a program otherwise.
func newSetupFixture(t *testing.T, isRunnable bool) *setupFixture {
	t.Helper()

	installDirectory := filepath.Join(t.TempDir(), "Safe RM")
	if err := os.Mkdir(installDirectory, 0o700); err != nil {
		t.Fatalf("💣 create the installation directory: %v", err)
	}

	fixture := &setupFixture{
		test: t, scratchPath: newHelper(t).scratchPath, home: t.TempDir(),
		notifierPath: filepath.Join(installDirectory, notifierName), startPath: filepath.Join(t.TempDir(), "notifier-start"),
	}
	fixture.installNotifier(isRunnable)

	return fixture
}

// installNotifier writes SafeRM Notify into the installation directory: a copy of this
// test binary when isRunnable is true, and a file that is not a program otherwise.
func (fixture *setupFixture) installNotifier(isRunnable bool) {
	fixture.test.Helper()

	notifierContents := []byte("not a program")

	if isRunnable {
		var err error
		if notifierContents, err = os.ReadFile(os.Args[0]); err != nil {
			fixture.test.Fatalf("💣 read the test binary: %v", err)
		}
	}

	if err := os.WriteFile(fixture.notifierPath, notifierContents, 0o700); err != nil { //nolint:gosec // G306: the stand-in is a program that its owner runs.
		fixture.test.Fatalf("💣 install the stand-in SafeRM Notify: %v", err)
	}
}

// start starts a setup helper process for the fixture with the supplied additional
// environment entries.
func (fixture *setupFixture) start(helperOptions ...string) *helperProcess {
	fixture.test.Helper()

	lifetime, cancelLifetime := context.WithTimeout(context.Background(), helperLimit)
	fixture.test.Cleanup(cancelLifetime)

	helper := &helperProcess{test: fixture.test, scratchPath: fixture.scratchPath, output: &bytes.Buffer{}}
	helper.command = exec.CommandContext(lifetime, os.Args[0]) //nolint:gosec // G204: the helper process is this test binary.

	helper.command.Env = append(os.Environ(), setupVariable+"="+fixture.scratchPath, homeVariable+"="+fixture.home,
		guiVariable+"="+filepath.Join(filepath.Dir(fixture.notifierPath), "saferm-app.exe"), startVariable+"="+fixture.startPath)
	helper.command.Env = append(helper.command.Env, helperOptions...)
	helper.command.Stdout = helper.output
	helper.command.Stderr = helper.output
	helper.start()

	return helper
}

// checkQuestion records a failed assertion unless the native message is owned by the
// helper's window, carries the catalog's question, has Yes and No and no Cancel, and has
// Yes as its default button.
func (fixture *setupFixture) checkQuestion(question windows.HWND) {
	fixture.test.Helper()

	if questionText := readMessage(fixture.test, question); questionText != appstrings.Text("dialog.notifyConsent") {
		fixture.test.Errorf("✗ the message is not the catalog's question: %q", questionText)
	}

	if ownerText := w32.GetWindowText(w32.GetWindow(uintptr(question), w32.GW_OWNER)); ownerText != ownerTitle {
		fixture.test.Errorf("✗ the question is not owned by the supplied window; its owner is titled %q", ownerText)
	}

	if w32.GetDlgItem(uintptr(question), w32.IDYES) == 0 || w32.GetDlgItem(uintptr(question), w32.IDNO) == 0 || w32.GetDlgItem(uintptr(question), w32.IDCANCEL) != 0 {
		fixture.test.Error("✗ the question does not offer exactly Yes and No")
	}

	if defaultID := w32.SendMessage(uintptr(question), buttonQuery, 0, 0); defaultID&0xFFFF != w32.IDYES {
		fixture.test.Errorf("✗ Yes is not the default button: %#x", defaultID)
	}
}

// checkNothing records a failed assertion when the Run key holds SafeRM Notify's value,
// the marker exists, or the stand-in has recorded a start.
func (fixture *setupFixture) checkNothing(when string) {
	fixture.test.Helper()

	if markerContents, isMarked := fixture.readMarker(); isMarked {
		fixture.test.Errorf("✗ %s: the marker exists: %q", when, markerContents)
	}

	fixture.checkUnregistered(when)
}

// checkRefusal records a failed assertion unless the marker holds the refusal, the Run
// key holds no SafeRM Notify value, and the stand-in does not start within settleTime.
func (fixture *setupFixture) checkRefusal(when string) {
	fixture.test.Helper()

	if markerContents, isMarked := fixture.readMarker(); !isMarked || strings.TrimSpace(markerContents) != refusalRecord {
		fixture.test.Errorf("✗ %s: the marker does not record the refusal: %q, %t", when, markerContents, isMarked)
	}

	fixture.checkUnregistered(when)
}

// checkUnregistered records a failed assertion when the Run key holds SafeRM Notify's
// value or the stand-in starts within settleTime.
func (fixture *setupFixture) checkUnregistered(when string) {
	fixture.test.Helper()

	if runData, hasRunValue := fixture.readRun(NotifierID); hasRunValue {
		fixture.test.Errorf("✗ %s: SafeRM Notify is registered: %q", when, runData)
	}

	if startedPath := fixture.awaitStart(settleTime); startedPath != "" {
		fixture.test.Errorf("✗ %s: SafeRM Notify started from %s", when, startedPath)
	}
}

// checkCompleted records a failed assertion unless the Run value holds the notifier's
// path between quotation marks, the stand-in started from that path, and the marker
// holds the path.
func (fixture *setupFixture) checkCompleted() {
	fixture.test.Helper()

	if runData, hasRunValue := fixture.readRun(NotifierID); !hasRunValue || runData != `"`+fixture.notifierPath+`"` {
		fixture.test.Errorf("✗ the Run value is not the quoted notifier path: %q, %t", runData, hasRunValue)
	}

	startedPath := fixture.awaitStart(helperLimit)
	startedFile, startedErr := os.Stat(startedPath)
	notifierFile, notifierErr := os.Stat(fixture.notifierPath)

	if startedErr != nil || notifierErr != nil || !os.SameFile(startedFile, notifierFile) {
		fixture.test.Errorf("✗ SafeRM Notify did not start from its installed path: %q, %v, %v", startedPath, startedErr, notifierErr)
	}

	if markerContents, isMarked := fixture.readMarker(); !isMarked || strings.TrimSpace(markerContents) != fixture.notifierPath {
		fixture.test.Errorf("✗ the marker does not hold the notifier path: %q, %t", markerContents, isMarked)
	}
}

// readRun returns the data of the named value in the scratch Run key and whether the
// value exists.
func (fixture *setupFixture) readRun(valueName string) (string, bool) {
	fixture.test.Helper()

	runKey, err := registry.OpenKey(registry.CURRENT_USER, fixture.scratchPath+runPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false
	} else if err != nil {
		fixture.test.Fatalf("💣 open the scratch Run key: %v", err)
	}
	defer runKey.Close()

	runData, _, err := runKey.GetStringValue(valueName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false
	} else if err != nil {
		fixture.test.Fatalf("💣 read the Run value %s: %v", valueName, err)
	}

	return runData, true
}

// writeRun writes the named value with the supplied data to the scratch Run key.
func (fixture *setupFixture) writeRun(valueName, runData string) {
	fixture.test.Helper()

	runKey, _, err := registry.CreateKey(registry.CURRENT_USER, fixture.scratchPath+runPath, registry.SET_VALUE)
	if err != nil {
		fixture.test.Fatalf("💣 create the scratch Run key: %v", err)
	}
	defer runKey.Close()

	if err = runKey.SetStringValue(valueName, runData); err != nil {
		fixture.test.Fatalf("💣 write the Run value %s: %v", valueName, err)
	}
}

// denyRunWrites creates the scratch Run key so that it denies setting values, and
// restores full access before the scratch key is deleted.
func (fixture *setupFixture) denyRunWrites() {
	fixture.test.Helper()

	runKey, _, err := registry.CreateKey(registry.CURRENT_USER, fixture.scratchPath+runPath, registry.ALL_ACCESS)
	if err != nil {
		fixture.test.Fatalf("💣 create the scratch Run key: %v", err)
	}
	defer runKey.Close()

	setAccess(fixture.test, runKey, "D:P(D;;0x0002;;;WD)(A;;KA;;;WD)")
	fixture.test.Cleanup(fixture.allowRunWrites)
}

// allowRunWrites gives everyone full access to the scratch Run key again, so that the
// scratch key can be deleted.
func (fixture *setupFixture) allowRunWrites() {
	fixture.test.Helper()

	deniedKey, err := registry.OpenKey(registry.CURRENT_USER, fixture.scratchPath+runPath, windows.WRITE_DAC)
	if err != nil {
		fixture.test.Errorf("✗ open the scratch Run key to restore its access: %v", err)

		return
	}
	defer deniedKey.Close()

	setAccess(fixture.test, deniedKey, "D:(A;;KA;;;WD)")
}

// readMarker returns the contents of the marker in the fixture's home directory and
// whether it exists.
func (fixture *setupFixture) readMarker() (string, bool) {
	fixture.test.Helper()

	markerContents, err := os.ReadFile(filepath.Join(fixture.home, config.Directory, setupFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	} else if err != nil {
		fixture.test.Fatalf("💣 read the marker: %v", err)
	}

	return string(markerContents), true
}

// writeMarker writes the supplied contents to the marker in the fixture's home
// directory.
func (fixture *setupFixture) writeMarker(markerContents string) {
	fixture.test.Helper()

	marker := filepath.Join(fixture.home, config.Directory, setupFile)
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		fixture.test.Fatalf("💣 create the marker directory: %v", err)
	}

	if err := os.WriteFile(marker, []byte(markerContents), 0o600); err != nil {
		fixture.test.Fatalf("💣 write the marker: %v", err)
	}
}

// awaitStart waits up to the supplied time for the stand-in's record of its start, and
// then for the stand-in to end. It returns the recorded executable path, or an empty
// string when the stand-in did not start in time.
func (fixture *setupFixture) awaitStart(wait time.Duration) string {
	fixture.test.Helper()

	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(pollInterval) {
		startRecord, err := os.ReadFile(fixture.startPath)
		if err != nil {
			continue
		}

		executablePath, processText, _ := strings.Cut(strings.TrimSpace(string(startRecord)), "\n")

		processID, err := strconv.ParseUint(processText, 10, 32)
		if err != nil {
			fixture.test.Fatalf("💣 read the stand-in's record %q: %v", startRecord, err)
		}

		// The stand-in's file can be deleted only after it ends.
		if standIn, openErr := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(processID)); openErr == nil {
			_, _ = windows.WaitForSingleObject(standIn, uint32(helperLimit/time.Millisecond))
			_ = windows.CloseHandle(standIn)
		}

		return executablePath
	}

	return ""
}

// awaitSetup waits for the setup helper process to end and returns its report.
func (helper *helperProcess) awaitSetup() setupReport {
	helper.test.Helper()

	var helperReport setupReport

	helper.finish(&helperReport)

	return helperReport
}

// recordStart is the stand-in SafeRM Notify. It writes its executable path and process
// ID, on two lines, to the file named by startVariable, and returns the process's exit
// status.
func recordStart() int {
	executablePath, err := os.Executable()
	if err == nil {
		startPath := os.Getenv(startVariable)
		if err = os.WriteFile(startPath+".partial", fmt.Appendf(nil, "%s\n%d\n", executablePath, os.Getpid()), 0o600); err == nil {
			err = os.Rename(startPath+".partial", startPath)
		}
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}

	return 0
}

// reportSetup is the setup helper process. It reads the machine, class, and user
// registry roots from the scratch path, supplies a window of its own as the question's
// owner, and reports one Setup call made on another thread. When desktopVariable is set,
// that thread may show no native message. When ownerlessVariable is set, it supplies no
// owner window. It returns the process's exit status.
func reportSetup(scratchPath string) int {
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

	var owner w32.HWND

	if os.Getenv(ownerlessVariable) == "" {
		ownerReady := make(chan w32.HWND)

		go runOwner(ownerReady)

		owner = <-ownerReady
	}

	exitStatus := make(chan int)

	go printSetup(readDesktop, owner, exitStatus)

	return <-exitStatus
}

// runOwner creates a visible window titled ownerTitle on a thread of its own, sends its
// handle, and dispatches that thread's messages until the process ends.
func runOwner(ownerReady chan<- w32.HWND) {
	runtime.LockOSThread()

	ownerReady <- w32.CreateWindowEx(0, windows.StringToUTF16Ptr("STATIC"), windows.StringToUTF16Ptr(ownerTitle), w32.WS_OVERLAPPEDWINDOW|w32.WS_VISIBLE,
		w32.CW_USEDEFAULT, w32.CW_USEDEFAULT, w32.CW_USEDEFAULT, w32.CW_USEDEFAULT, 0, 0, 0, nil)

	var message w32.MSG
	for w32.GetMessage(&message, 0, 0, 0) > 0 {
		w32.TranslateMessage(&message)
		w32.DispatchMessage(&message)
	}
}

// printSetup calls Setup with the helper's home directory, GUI executable, and owner
// window, and prints the outcome as a setupReport. It first moves its thread to the
// supplied desktop, unless that is zero. It sends the process's exit status.
func printSetup(readDesktop uintptr, owner w32.HWND, exitStatus chan<- int) {
	// The thread that moves to the desktop is the one that shows the question.
	runtime.LockOSThread()

	if err := enterDesktop(readDesktop); err != nil {
		fmt.Fprintln(os.Stderr, err)

		exitStatus <- 2

		return
	}

	var helperReport setupReport

	if err := Setup(os.Getenv(homeVariable), os.Getenv(guiVariable), owner); err != nil {
		helperReport = setupReport{Failure: err.Error(), IsSetup: errors.Is(err, errs.ErrNotifierSetup), IsUnshown: errors.Is(err, errs.ErrMessageShow)}
	}

	if err := json.NewEncoder(os.Stdout).Encode(helperReport); err != nil {
		fmt.Fprintln(os.Stderr, err)

		exitStatus <- 2

		return
	}

	exitStatus <- 0
}
