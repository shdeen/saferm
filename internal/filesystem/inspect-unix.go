//go:build unix

package filesystem

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// inspectEntry inspects the path without following its final symbolic link. It
// returns the device and inode numbers as the item’s identity, together with
// its metadata.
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
