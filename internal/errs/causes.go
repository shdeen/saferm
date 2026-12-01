package errs

import "errors"

// HasOnlyCauses reports whether all causes of a joined error match an accepted
// error, checking nested joins recursively. If the error contains no join, it
// matches the error itself against the accepted errors.
func HasOnlyCauses(err error, accepted ...error) bool {
	var joinedErr interface{ Unwrap() []error }
	if errors.As(err, &joinedErr) {
		for _, cause := range joinedErr.Unwrap() {
			if !HasOnlyCauses(cause, accepted...) {
				return false
			}
		}

		return true
	}

	for _, acceptedErr := range accepted {
		if errors.Is(err, acceptedErr) {
			return true
		}
	}

	return false
}
