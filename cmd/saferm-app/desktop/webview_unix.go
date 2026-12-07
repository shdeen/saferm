//go:build darwin || linux

package desktop

// RequireWebView returns true and nil on macOS and Linux, where the desktop window does
// not use the WebView2 Runtime.
func RequireWebView() (bool, error) {
	return true, nil
}
