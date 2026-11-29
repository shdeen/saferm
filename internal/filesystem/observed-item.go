package filesystem

import (
	"fmt"
	"io/fs"
	"time"

	"github.com/shdeen/saferm/internal/errs"
)

// ObservedItem describes the item at a path as it was at one moment, so that a
// later observation of the path can tell whether the path still holds the same
// unchanged item.
//   - Path: the path that was observed
//   - Identity: the identity that the volume gives the item, which no other item on the volume has at the same time
//   - Type: the item's type bits, which are zero for a regular file
//   - ModifiedAt: the item's modification time, at the volume's precision
//   - Size: the length in bytes of a regular file, and zero for any other item
type ObservedItem struct {
	Path       string      `json:"path"`
	Identity   string      `json:"identity"`
	Type       fs.FileMode `json:"type"`
	ModifiedAt time.Time   `json:"modifiedAt"`
	Size       int64       `json:"size"`
}

// ObserveItem returns the description of the item at the path. It inspects the
// directory entry itself, so it describes a symbolic link and not the item
// that the link points to. It returns ErrFileInspect when the path holds
// nothing or cannot be inspected.
func ObserveItem(path string) (ObservedItem, error) {
	identity, entryInfo, err := inspectEntry(path)
	if err != nil {
		return ObservedItem{}, fmt.Errorf("%q: %w: %w", path, errs.ErrFileInspect, err)
	}

	item := ObservedItem{Path: path, Identity: identity, Type: entryInfo.Mode().Type(), ModifiedAt: entryInfo.ModTime().UTC()}
	if entryInfo.Mode().IsRegular() {
		item.Size = entryInfo.Size()
	}

	return item, nil
}

// Matches reports whether the later observation describes the same unchanged
// item at the same path: every value of the two observations is equal.
func (item *ObservedItem) Matches(later *ObservedItem) bool {
	return item.Path == later.Path && item.Identity == later.Identity && item.Type == later.Type && item.Size == later.Size && item.ModifiedAt.Equal(later.ModifiedAt)
}
