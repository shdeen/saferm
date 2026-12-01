package filesystem

// Invariants tested:
//  1. Observed items: Two observations of a path match only while the path holds the same unchanged item, and an observation still matches after it is written as JSON and read back.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shdeen/saferm/internal/errs"
)

// TestObservedItems verifies invariant #1: Observed items.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A file observed twice gives two observations that match, and the first
// still matches the second after it is written as JSON and read back. The
// observation holds the path, a file identity, the size of the file, and no
// type bits. The first observation matches none of these later ones: the file
// after bytes were appended to it; the file after its modification time
// changed; a different file that took the path with the same size and the same
// modification time; a directory at the path; and the same file observed under
// another path. A directory holds the directory type bit and a size of zero. A
// symbolic link is observed as the link, not as the file that it points to. A
// path that holds nothing returns the inspection error.
func TestObservedItems(t *testing.T) {
	directory := t.TempDir()
	observedPath, otherPath := filepath.Join(directory, "report.txt"), filepath.Join(directory, "other.txt")

	for _, file := range []string{observedPath, otherPath} {
		if err := os.WriteFile(file, []byte("contents"), 0o600); err != nil {
			t.Fatalf("💣 fixture file: %v", err)
		}
	}

	first, err := ObserveItem(observedPath)
	if err != nil {
		t.Fatalf("💣 first observation: %v", err)
	}

	if first.Path != observedPath || first.Identity == "" || first.Type != 0 || first.Size != int64(len("contents")) {
		t.Errorf("✗ file observation: %+v", first)
	}

	encoded, err := json.Marshal(first)

	var decoded ObservedItem
	if err = errors.Join(err, json.Unmarshal(encoded, &decoded)); err != nil {
		t.Fatalf("💣 observation JSON: %v", err)
	}

	if again, err := ObserveItem(observedPath); err != nil || !first.Matches(&again) || !decoded.Matches(&again) {
		t.Errorf("✗ unchanged file: %+v, %v", again, err)
	}

	if hardLink := filepath.Join(directory, "hard link.txt"); os.Link(observedPath, hardLink) == nil {
		if linked, err := ObserveItem(hardLink); err != nil || linked.Identity != first.Identity || first.Matches(&linked) {
			t.Errorf("✗ same file under another path: %+v, %v", linked, err)
		}
	}

	if err = os.WriteFile(observedPath, []byte("contents and more"), 0o600); err != nil {
		t.Fatalf("💣 append bytes: %v", err)
	}

	observeChanged(t, &first, observedPath, "appended bytes")

	earlierTime := first.ModifiedAt.Add(-time.Hour)
	if err = errors.Join(os.WriteFile(observedPath, []byte("contents"), 0o600), os.Chtimes(observedPath, earlierTime, earlierTime)); err != nil {
		t.Fatalf("💣 change modification time: %v", err)
	}

	observeChanged(t, &first, observedPath, "changed modification time")

	if err = errors.Join(os.Chtimes(otherPath, first.ModifiedAt, first.ModifiedAt), os.Rename(otherPath, observedPath)); err != nil {
		t.Fatalf("💣 put a different file at the path: %v", err)
	}

	if different := observeChanged(t, &first, observedPath, "different file with the same size and time"); different.Size != first.Size || !different.ModifiedAt.Equal(first.ModifiedAt) || different.Identity == first.Identity {
		t.Errorf("✗ the different file is not told apart by its identity alone: %+v", different)
	}

	if err = errors.Join(os.Remove(observedPath), os.Mkdir(observedPath, 0o700)); err != nil {
		t.Fatalf("💣 put a directory at the path: %v", err)
	}

	if observedDirectory := observeChanged(t, &first, observedPath, "directory"); observedDirectory.Type != os.ModeDir || observedDirectory.Size != 0 {
		t.Errorf("✗ directory observation: %+v", observedDirectory)
	}

	if link := filepath.Join(directory, "link"); os.Symlink(observedPath, link) == nil {
		if observedLink, err := ObserveItem(link); err != nil || observedLink.Type != os.ModeSymlink || observedLink.Size != 0 {
			t.Errorf("✗ symbolic link observation: %+v, %v", observedLink, err)
		}
	}

	if _, err := ObserveItem(filepath.Join(directory, "absent")); !errors.Is(err, errs.ErrFileInspect) {
		t.Errorf("✗ absent path: %v", err)
	}

	if !t.Failed() {
		t.Log("✓ observations match only the same unchanged item")
	}
}

// observeChanged inspects the path after the named change and returns the
// observation. It reports a test failure if inspection fails or the earlier
// observation still matches.
func observeChanged(t *testing.T, earlier *ObservedItem, path, change string) ObservedItem {
	t.Helper()

	changed, err := ObserveItem(path)
	if err != nil || earlier.Matches(&changed) {
		t.Errorf("✗ %s still matches the first observation: %+v, %v", change, changed, err)
	}

	return changed
}
