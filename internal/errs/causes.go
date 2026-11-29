package errs

import "errors"

// HasOnlyCauses reports whether every cause that the error joins is one of the
// accepted errors. An error that joins no causes must be one of them itself,
// and no error has none of them.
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
