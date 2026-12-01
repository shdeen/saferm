// Package filesystem owns path inspection and recoverable file transfers.
package filesystem

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shdeen/saferm/internal/errs"
)

// Resolve returns an absolute path after expanding a leading home-directory
// abbreviation and resolving symbolic links in existing parent directories. It
// keeps the final component and any missing parents. Blank input returns
// ErrInputMissing, and a parent that cannot be resolved as a directory returns
// ErrPathResolve.
func Resolve(path, home string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%w", errs.ErrInputMissing)
	}

	absolute, err := filepath.Abs(ExpandHome(path, home))
	if err != nil {
		return "", fmt.Errorf("%q: %w: %w", path, errs.ErrPathResolve, err)
	}

	parent := filepath.Dir(absolute)
	components := []string{filepath.Base(absolute)}

	for {
		resolved, resolveErr := filepath.EvalSymlinks(parent)
		if resolveErr == nil {
			parentInfo, inspectErr := os.Stat(resolved)
			if inspectErr != nil {
				return "", fmt.Errorf("%q: %w: %w", path, errs.ErrPathResolve, inspectErr)
			}

			if !parentInfo.IsDir() {
				return "", fmt.Errorf("%q: %w", path, errs.ErrPathResolve)
			}

			for _, component := range slices.Backward(components) {
				resolved = filepath.Join(resolved, component)
			}

			return resolved, nil
		}

		if !errors.Is(resolveErr, os.ErrNotExist) || filepath.Dir(parent) == parent {
			return "", fmt.Errorf("%q: %w: %w", path, errs.ErrPathResolve, resolveErr)
		}

		components = append(components, filepath.Base(parent))
		parent = filepath.Dir(parent)
	}
}

// Exists reports whether an item exists at the path. It does not follow a
// symbolic link in the final component, so a dangling link exists.
func Exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("%q: %w: %w", path, errs.ErrFileInspect, err)
	}

	return true, nil
}

// Contains reports whether the candidate path is the directory itself or lies
// anywhere beneath it. It compares the two paths without reading the filesystem.
func Contains(directory, candidate string) bool {
	relative, err := filepath.Rel(directory, candidate)

	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// containsFile reports whether any existing parent of the candidate path
// identifies the supplied directory, including through a symbolic link or
// another spelling of its name.
func containsFile(directoryInfo os.FileInfo, candidate string) bool {
	for ancestor := filepath.Dir(candidate); ; ancestor = filepath.Dir(ancestor) {
		if ancestorInfo, err := os.Stat(ancestor); err == nil && os.SameFile(directoryInfo, ancestorInfo) {
			return true
		}

		if filepath.Dir(ancestor) == ancestor {
			return false
		}
	}
}

// CheckTransfer returns the source item’s file information if the paths permit
// a transfer. It rejects overlapping paths and paths that identify the same
// item. An occupied destination returns ErrFileExists unless overwriting is
// allowed.
func CheckTransfer(source, destination string, overwrite bool) (os.FileInfo, error) {
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return nil, fmt.Errorf("%q: %w: %w", source, errs.ErrFileInspect, err)
	}

	if source == destination || Contains(destination, source) || (sourceInfo.IsDir() && (Contains(source, destination) || containsFile(sourceInfo, destination))) {
		return nil, fmt.Errorf("%q → %q: %w", source, destination, errs.ErrFileOverlap)
	}

	destinationInfo, err := os.Lstat(destination)
	if errors.Is(err, os.ErrNotExist) {
		return sourceInfo, nil
	}

	if err != nil {
		return nil, fmt.Errorf("%q: %w: %w", destination, errs.ErrFileInspect, err)
	}

	if os.SameFile(sourceInfo, destinationInfo) || (destinationInfo.IsDir() && containsFile(destinationInfo, source)) {
		return nil, fmt.Errorf("%q → %q: %w", source, destination, errs.ErrFileOverlap)
	}

	if !overwrite {
		return nil, fmt.Errorf("%q: %w", destination, errs.ErrFileExists)
	}

	return sourceInfo, nil
}

// ResolveMove returns the destination for a move between two resolved paths.
// For a source that is neither a directory nor a symbolic link and a
// destination that names a directory, it resolves the source name inside that
// directory. Otherwise it returns the supplied destination.
func ResolveMove(source, destination string) (string, error) {
	if sourceInfo, err := os.Lstat(source); err == nil && !sourceInfo.IsDir() && sourceInfo.Mode()&os.ModeSymlink == 0 {
		if destinationInfo, err := os.Stat(destination); err == nil && destinationInfo.IsDir() {
			return Resolve(filepath.Join(destination, filepath.Base(source)), "")
		}
	}

	return destination, nil
}

// ExpandHome replaces a leading ~ with the home directory when the ~ stands
// alone or precedes a slash or backslash. It also converts the path's slashes
// to the operating system's separator.
func ExpandHome(path, home string) string {
	if path == "~" {
		return home
	}

	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		return filepath.Join(home, filepath.FromSlash(path[2:]))
	}

	return filepath.FromSlash(path)
}

// Permissions for newly created private SafeRM data.
//   - PrivateDirectoryMode: the owner may read, write, and enter the directory.
//   - PrivateFileMode: the owner may read and write the file.
const (
	PrivateDirectoryMode os.FileMode = 0o700
	PrivateFileMode      os.FileMode = 0o600
)
