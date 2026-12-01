//go:build windows

package filesystem

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// inspectEntry opens the path without following a reparse point and returns the
// item’s identity and metadata from that handle.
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

// readIdentity returns a volume serial number and file ID for the open handle.
// If extended file information is unavailable, it uses the volume serial number
// and the 64-bit file index.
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
