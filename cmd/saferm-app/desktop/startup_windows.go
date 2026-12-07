package desktop

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// runKey is the path of the current user's Run key, whose values Windows starts at sign-in.
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// declinedSetup is what the setup marker records after the user declines to start SafeRM
// Notify at sign-in.
const declinedSetup = "declined"

// registerNotifier asks the user whether SafeRM Notify should start now and at sign-in,
// unless its Run registry value already exists. It returns what the setup marker records:
// the notifier path, or declinedSetup.
//   - An existing Run value is kept unchanged, and nothing is asked or started.
//   - The question is a native message owned by the supplied window, with Yes as its
//     default button. Without an owner window, nothing is asked.
//   - No registers and starts nothing.
//   - Yes writes the quoted notifier path in the Run key and starts the notifier. A Run
//     value that appeared while the question was open is kept unchanged instead, and
//     nothing is started.
//
// It returns ErrNotifierSetup when the Run key cannot be read, when the question cannot
// be shown, which also wraps ErrMessageShow, or when the notifier cannot be registered or
// started, and no setup is recorded.
func registerNotifier(notifierPath string, owner uintptr) (string, error) {
	isRegistered, err := readRegistration()
	if err != nil {
		return "", err
	}

	if isRegistered {
		return notifierPath, nil
	}

	// Without SafeRM's window, the question would appear on its own. Nothing is asked, and
	// with no setup recorded, the next launch asks again.
	if owner == 0 {
		return "", fmt.Errorf("%w: %w", errs.ErrNotifierSetup, errs.ErrMessageShow)
	}

	button, err := showMessage(windows.HWND(owner), appstrings.Text("dialog.notifyConsent"), windows.MB_YESNO|windows.MB_DEFBUTTON1)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrNotifierSetup, err)
	}

	if button != w32.IDYES {
		return declinedSetup, nil
	}

	// A Run value for SafeRM Notify may have appeared while the question was open.
	isRegistered, err = readRegistration()
	if err != nil {
		return "", err
	}

	if isRegistered {
		return notifierPath, nil
	}

	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrNotifierSetup, err)
	}

	err = startNotifier(key, notifierPath)
	if closeErr := key.Close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("%w: %w", errs.ErrNotifierSetup, closeErr))
	}

	if err != nil {
		return "", err
	}

	return notifierPath, nil
}

// readRegistration reports whether SafeRM Notify's value exists in the Run key, which it
// opens for reading only. A missing Run key holds no value. It returns ErrNotifierSetup
// when the key or the value cannot be read.
func readRegistration() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("%w: %w", errs.ErrNotifierSetup, err)
	}

	_, _, valueErr := key.GetStringValue(NotifierID)
	if closeErr := key.Close(); closeErr != nil {
		return false, fmt.Errorf("%w: %w", errs.ErrNotifierSetup, closeErr)
	}

	if errors.Is(valueErr, registry.ErrNotExist) {
		return false, nil
	} else if valueErr != nil {
		return false, fmt.Errorf("%w: %w", errs.ErrNotifierSetup, valueErr)
	}

	return true, nil
}

// startNotifier writes the quoted notifier path as SafeRM Notify's value in the open Run
// key and starts the notifier in a new process group, waiting for it in the background.
// When the notifier cannot start, it deletes the value that it wrote. It returns
// ErrNotifierSetup when the value cannot be written or deleted, or the notifier cannot
// start.
func startNotifier(key registry.Key, notifierPath string) error {
	if err := key.SetStringValue(NotifierID, syscall.EscapeArg(notifierPath)); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrNotifierSetup, err)
	}

	command := exec.Command(notifierPath) //nolint:noctx // SafeRM Notify must continue after the GUI exits.

	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}

	if err := command.Start(); err != nil {
		return fmt.Errorf("%q: %w: %w", notifierPath, errs.ErrNotifierSetup, errors.Join(err, key.DeleteValue(NotifierID)))
	}
	go waitProcess(command)

	return nil
}
