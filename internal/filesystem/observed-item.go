package filesystem

import (
	"fmt"
	"io/fs"
	"time"

	"github.com/shdeen/saferm/internal/errs"
)

// ObservedItem records the identity and metadata of an item at the time of
// inspection. JSON and TypeScript lowercase the first letter of the listed Go
// field names, as in modifiedAt.
//   - Path: the path that was inspected.
//   - Identity: the filesystem identifier of the item on its volume.
//   - Type: the file type bits, or zero for a regular file.
//   - ModifiedAt: the modification time reported by the filesystem, expressed in UTC.
//   - Size: the number of bytes in a regular file, or zero for another item type.
type ObservedItem struct {
	Path       string      `json:"path"`
	Identity   string      `json:"identity"`
	Type       fs.FileMode `json:"type"`
	ModifiedAt time.Time   `json:"modifiedAt"`
	Size       int64       `json:"size"`
}

// ObserveItem inspects the item at the supplied path and returns its identity
// and metadata. It inspects a final symbolic link without following it and
// returns ErrFileInspect if inspection fails.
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

// Matches reports whether both observations have the same path, identity, type,
// size, and modification time.
func (item *ObservedItem) Matches(later *ObservedItem) bool {
	return item.Path == later.Path && item.Identity == later.Identity && item.Type == later.Type && item.Size == later.Size && item.ModifiedAt.Equal(later.ModifiedAt)
}
