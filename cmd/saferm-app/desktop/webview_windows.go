package desktop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Registration and download of the Evergreen WebView2 Runtime.
//   - runtimeKey: registry path of the runtime's registration below the machine's root key and the current user's root key
//   - versionValue: name of the registration's version value
//   - versionLength: count of numbers in a runtime version
//   - downloadAddress: Microsoft's address for the Evergreen Bootstrapper
const (
	runtimeKey      = `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	versionValue    = "pv"
	versionLength   = 4
	downloadAddress = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
)

// RequireWebView reports whether the Evergreen WebView2 Runtime, which draws the desktop
// window, is registered for the machine or for the current user. A version above 0.0.0.0
// in either registration is sufficient, whatever the other one holds.
//   - With no such version, and a registration that could not be read, it shows the read
//     error in a native message and returns that error.
//   - With no such version and both registrations read, it offers Microsoft's download in a
//     native message. It then returns an error only when a message cannot be shown or the
//     accepted download cannot be opened.
func RequireWebView() (bool, error) {
	// On 64-bit Windows, the machine's registration is in the 32-bit registry view.
	hasMachine, machineErr := hasRuntime(registry.LOCAL_MACHINE, "HKEY_LOCAL_MACHINE", registry.WOW64_32KEY)
	hasUser, userErr := hasRuntime(registry.CURRENT_USER, "HKEY_CURRENT_USER", 0)

	if hasMachine || hasUser {
		return true, nil
	}

	if readErr := errors.Join(machineErr, userErr); readErr != nil {
		diagnostic := fmt.Sprintf(appstrings.Text("dialog.webViewRead"), errs.Unescape(readErr.Error()))
		_, showErr := showMessage(0, diagnostic, windows.MB_OK|windows.MB_ICONERROR)

		return false, errors.Join(readErr, showErr)
	}

	return false, offerDownload()
}

// hasRuntime reports whether the runtime's registration below the supplied root key, read
// in the supplied registry view, holds a version above 0.0.0.0. When the registration
// cannot be read, it returns ErrWebViewRead with the registration's name and the Windows
// error.
func hasRuntime(rootKey registry.Key, rootName string, registryView uint32) (bool, error) {
	var (
		version   string
		valueType uint32
	)

	registration, err := registry.OpenKey(rootKey, runtimeKey, registry.QUERY_VALUE|registryView)
	if err == nil {
		version, valueType, err = registration.GetStringValue(versionValue)
		err = errors.Join(err, registration.Close())
	}

	// A missing key, a missing value, and a value of another type all register no version.
	if err == nil || errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) {
		return valueType == registry.SZ && isVersion(version), nil
	}

	return false, fmt.Errorf("%q: %w: %w", rootName+`\`+runtimeKey, errs.ErrWebViewRead, err)
}

// isVersion reports whether the supplied registry value is a runtime version above
// 0.0.0.0: four numbers of ASCII digits separated by periods, at least one of them above
// zero.
func isVersion(version string) bool {
	versionNumbers := strings.Split(version, ".")
	if len(versionNumbers) != versionLength {
		return false
	}

	isAboveZero := false

	for _, versionNumber := range versionNumbers {
		if versionNumber == "" || strings.Trim(versionNumber, "0123456789") != "" {
			return false
		}

		isAboveZero = isAboveZero || strings.Trim(versionNumber, "0") != ""
	}

	return isAboveZero
}

// offerDownload asks in a native message whether to download Microsoft's Evergreen
// Bootstrapper, with Cancel as the default answer.
//   - OK opens downloadAddress in the default browser. If Windows cannot open it, a second
//     message shows the address and the result is ErrWebViewDownload.
//   - Any other answer opens nothing and returns nil.
func offerDownload() error {
	button, err := showMessage(0, appstrings.Text("dialog.webViewOffer"), windows.MB_OKCANCEL|windows.MB_DEFBUTTON2)
	if err != nil || button != w32.IDOK {
		return err
	}

	address, err := windows.UTF16PtrFromString(downloadAddress)
	if err == nil {
		err = windows.ShellExecute(0, nil, address, nil, nil, windows.SW_SHOWNORMAL)
	}

	if err == nil {
		return nil
	}

	_, showErr := showMessage(0, fmt.Sprintf(appstrings.Text("dialog.webViewAddress"), downloadAddress), windows.MB_OK)

	return errors.Join(fmt.Errorf("%q: %w: %w", downloadAddress, errs.ErrWebViewDownload, err), showErr)
}

// showMessage shows a native message owned by the supplied window, or by no window when
// the owner is zero, with the application's name as its caption and the supplied style.
// It returns the ID of the chosen button, or ErrMessageShow when Windows cannot show the
// message.
func showMessage(owner windows.HWND, message string, style uint32) (int32, error) {
	var button int32

	caption, captionErr := windows.UTF16PtrFromString(appstrings.Text("notification.appName"))
	body, bodyErr := windows.UTF16PtrFromString(message)

	err := errors.Join(captionErr, bodyErr)
	if err == nil {
		button, err = windows.MessageBox(owner, body, caption, style)
	}

	if err != nil {
		return 0, fmt.Errorf("%q: %w: %w", message, errs.ErrMessageShow, err)
	}

	return button, nil
}
