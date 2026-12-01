package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
	"unsafe"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// shutdownTimeout limits the wait for SafeRM Notify to exit after a stop request.
const shutdownTimeout = 10 * time.Second

// ForwardActivation sends the command line and working directory to the named running
// instance. It returns false when no window is found or the message cannot be prepared.
// A forwarded --quit request to SafeRM Notify also waits for that process to exit.
func ForwardActivation(applicationID string) (bool, error) {
	windowClass := windows.StringToUTF16Ptr("wails-app-" + applicationID + "-sic")
	windowName := windows.StringToUTF16Ptr("wails-app-" + applicationID + "-siw")
	findWindow := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")

	// #nosec G103 -- The UTF-16 names remain alive for this synchronous OS call.
	window, _, _ := findWindow.Call(w32.HWND_MESSAGE, 0, uintptr(unsafe.Pointer(windowClass)), uintptr(unsafe.Pointer(windowName))) //nolint:errcheck // A missing window is normal; only the returned handle establishes an existing instance.
	if window == 0 {
		return false, nil
	}

	workingDirectory, err := os.Getwd()
	if err != nil {
		return false, fmt.Errorf("%w: %w", errs.ErrApplicationLaunch, err)
	}

	document, err := json.Marshal(application.SecondInstanceData{Args: os.Args, WorkingDir: workingDirectory})
	if err != nil {
		return false, fmt.Errorf("%w: %w", errs.ErrApplicationLaunch, err)
	}

	stopNotifier := applicationID == NotifierID && len(os.Args) == 2 && os.Args[1] == "--quit"

	return true, deliverActivation(window, string(document), stopNotifier)
}

// deliverActivation sends the activation document to the supplied window. When
// stopping SafeRM Notify, it waits up to shutdownTimeout for the process to exit.
// It returns ErrNotifierStop if it cannot identify or open the process, or if the
// wait fails or times out.
func deliverActivation(window w32.HWND, document string, stopNotifier bool) error {
	var process windows.Handle

	if stopNotifier {
		var processID uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(window), &processID); err != nil {
			return fmt.Errorf("%w: %w", errs.ErrNotifierStop, err)
		}

		var err error

		process, err = windows.OpenProcess(windows.SYNCHRONIZE, false, processID)
		if err != nil {
			return fmt.Errorf("%w: %w", errs.ErrNotifierStop, err)
		}
		defer windows.CloseHandle(process) //nolint:errcheck // Closing the local handle cannot change the process's exit outcome.
	}

	w32.SendMessageToWindow(window, document)

	if process != 0 {
		status, err := windows.WaitForSingleObject(process, uint32(shutdownTimeout/time.Millisecond))
		if err != nil {
			return fmt.Errorf("%w: %w", errs.ErrNotifierStop, err)
		}

		if status != windows.WAIT_OBJECT_0 {
			return errs.ErrNotifierStop
		}
	}

	return nil
}
