//go:build windows

package filesystem

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// inspectEntry returns the identity and the file information of the directory
// entry at the path, both read through one handle that does not follow a
// reparse point.
//
//nolint:wrapcheck // ObserveItem adds the path and the inspection sentinel.
func inspectEntry(path string) (identity string, entryInfo os.FileInfo, resultErr error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", nil, err
	}

	handle, err := windows.CreateFile(pathPointer, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", nil, err
	}

	entry := os.NewFile(uintptr(handle), path)
	if entry == nil {
		return "", nil, errors.Join(errors.ErrUnsupported, windows.CloseHandle(handle))
	}

	entryInfo, err = entry.Stat()
	if err == nil {
		identity, err = readIdentity(handle)
	}

	if inspectErr := errors.Join(err, entry.Close()); inspectErr != nil {
		return "", nil, inspectErr
	}

	return identity, entryInfo, nil
}

// readIdentity returns the identity of the entry that the handle is open on:
// the volume's serial number and the entry's 128-bit file ID or, on a volume
// that has no such IDs, its 64-bit file index.
//
//nolint:wrapcheck // ObserveItem adds the path and the inspection sentinel.
func readIdentity(handle windows.Handle) (string, error) {
	// The buffer receives a FILE_ID_INFO: an 8-byte volume serial number, then
	// a 16-byte file ID.
	var fileID [24]byte
	if err := windows.GetFileInformationByHandleEx(handle, windows.FileIdInfo, &fileID[0], uint32(len(fileID))); err == nil {
		return hex.EncodeToString(fileID[:]), nil
	}

	var handleInformation windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &handleInformation); err != nil {
		return "", err
	}

	return fmt.Sprintf("%08x:%08x%08x", handleInformation.VolumeSerialNumber, handleInformation.FileIndexHigh, handleInformation.FileIndexLow), nil
}
