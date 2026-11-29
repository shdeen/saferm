//go:build unix

package filesystem

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// inspectEntry returns the identity and the file information of the directory
// entry at the path, both read by one inspection that does not follow a
// symbolic link. The identity is the entry's device number and inode number.
//
//nolint:wrapcheck // ObserveItem adds the path and the inspection sentinel.
func inspectEntry(path string) (identity string, entryInfo os.FileInfo, resultErr error) {
	entryInfo, err := os.Lstat(path)
	if err != nil {
		return "", nil, err
	}

	status, isStatus := entryInfo.Sys().(*syscall.Stat_t)
	if !isStatus {
		return "", nil, errors.ErrUnsupported
	}

	return fmt.Sprintf("%d:%d", status.Dev, status.Ino), entryInfo, nil
}
