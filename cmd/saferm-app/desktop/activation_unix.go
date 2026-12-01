//go:build darwin || linux

package desktop

// ForwardActivation returns false and nil on macOS and Linux, where the application
// handles second launches itself.
func ForwardActivation(_ string) (bool, error) {
	return false, nil
}
