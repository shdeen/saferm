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

// Resolve returns the absolute form of a path, expanding a leading ~ to the
// home directory and resolving the symbolic links in its parent directories. A
// symbolic link in the final component stays unresolved, and trailing components
// that do not exist are kept as given. It returns ErrInputMissing for a blank
// path and ErrPathResolve when an existing parent is not a directory.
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

// containsFile reports whether the directory holds the candidate path at any
// depth. It compares the directory with each existing ancestor of the path as
// files, so it also recognizes a directory that the path reaches under another
// name: another spelling on a volume that ignores letter case, or a symbolic
// link.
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

// CheckTransfer verifies that the source can be transferred to the destination
// and returns the source's file information. It returns ErrFileOverlap when the
// two paths are the same, when one contains the other, and when both name the
// same file, as two spellings do on a volume that ignores letter case and as
// two hard links do. A directory contains a path that reaches it under another
// name as well. It returns ErrFileExists when the destination is occupied by
// another item and overwriting is not allowed.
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

// ResolveMove returns the path that receives a moved source. A file moved to
// an existing directory, or to a symbolic link that points to one, is received
// by the item of the file's own name inside that directory. Every other move
// is received by the destination itself: a move to a path that is free or that
// holds a file, and a move of a directory, of a symbolic link, or of a source
// that cannot be inspected, which CheckTransfer reports. Both paths are
// resolved paths. ResolveMove changes no files.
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

// PrivateDirectoryMode and PrivateFileMode restrict new SafeRM data to its owner.
const (
	PrivateDirectoryMode os.FileMode = 0o700
	PrivateFileMode      os.FileMode = 0o600
)
