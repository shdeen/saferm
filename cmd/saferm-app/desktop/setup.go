// Package desktop handles operating system integration for the SafeRM GUI and notifier,
// including launch requests, login registration, and error logging.
package desktop

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
)

// NotifierID identifies SafeRM Notify to the operating system.
const NotifierID = "com.shdeen.saferm.notify"

// setupFile names the marker file that records SafeRM Notify's registration.
const setupFile = "notifications.setup"

// Setup configures the notifier packaged with the GUI unless it is missing or the
// registration marker already exists.
//   - Registers the notifier to start at login. On Windows, it first asks the user in a
//     native message owned by the supplied window; other systems ignore the owner.
//   - Writes the notifier's executable path, or the user's refusal, to a marker under the
//     supplied home directory.
func Setup(home, guiExecutable string, owner uintptr) error {
	marker := filepath.Join(home, config.Directory, setupFile)
	if _, err := os.Stat(marker); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%q: %w: %w", marker, errs.ErrNotifierSetup, err)
	}

	notifierPath := notifierExecutablePath(guiExecutable)
	if _, err := os.Stat(notifierPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("%q: %w: %w", notifierPath, errs.ErrNotifierSetup, err)
	}

	setupRecord, err := registerNotifier(notifierPath, owner)
	if err != nil {
		return err
	}

	if err = os.MkdirAll(filepath.Dir(marker), filesystem.PrivateDirectoryMode); err != nil {
		return fmt.Errorf("%q: %w: %w", marker, errs.ErrNotifierSetup, err)
	}

	if err = os.WriteFile(marker, []byte(setupRecord+"\n"), filesystem.PrivateFileMode); err != nil {
		return fmt.Errorf("%q: %w: %w", marker, errs.ErrNotifierSetup, err)
	}

	return nil
}

// notifierExecutablePath returns the packaged notifier path for the supplied GUI
// executable on the current operating system.
func notifierExecutablePath(guiExecutable string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(filepath.Dir(guiExecutable), "..", "Library", "LoginItems", "SafeRM Notify.app", "Contents", "MacOS", "saferm-notify")
	}

	notifierName := "saferm-notify"
	if runtime.GOOS == "windows" {
		notifierName += ".exe"
	}

	return filepath.Join(filepath.Dir(guiExecutable), notifierName)
}

// waitProcess waits for the started process to exit and logs its failure.
func waitProcess(command *exec.Cmd) {
	if err := command.Wait(); err != nil {
		LogError(err)
	}
}

// LogError appends the error to notifications.log in the SafeRM directory with a UTC
// timestamp and process ID. It returns immediately for a nil error. If the log cannot
// be opened, it sends both the original and setup errors to the standard logger.
func LogError(operationErr error) {
	if operationErr == nil {
		return
	}

	home, err := config.Home()
	if err != nil {
		log.Print(errors.Join(operationErr, err))

		return
	}

	directory := filepath.Join(home, config.Directory)
	if err = os.MkdirAll(directory, filesystem.PrivateDirectoryMode); err != nil {
		log.Print(errors.Join(operationErr, err))

		return
	}

	file, err := os.OpenFile(filepath.Join(directory, "notifications.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, filesystem.PrivateFileMode)
	if err != nil {
		log.Print(errors.Join(operationErr, err))

		return
	}

	logger := log.New(file, fmt.Sprintf("pid=%d ", os.Getpid()), log.Ldate|log.Ltime|log.LUTC)
	logger.Print(operationErr)

	if err = file.Close(); err != nil {
		log.Print(err)
	}
}
