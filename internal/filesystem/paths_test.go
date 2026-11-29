package filesystem

// Invariants tested:
//  1. Path resolution: Missing destination components remain under the resolved existing parent.
//  2. Home expansion: Leading home components expand with either supported separator.
//  3. Directory parents: A file cannot serve as a parent of a resolved destination.
//  4. Move targets: A file moved to an existing directory is received by the item of the file's name inside that directory, and every other move is received by its destination.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/shdeen/saferm/internal/errs"
)

// TestMissingParents verifies invariant #1: Path resolution.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// Resolving a destination whose parent components do not yet exist returns an
// absolute path beneath the canonical existing parent without creating files.
func TestMissingParents(t *testing.T) {
	home := t.TempDir()

	canonical, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	resolved, err := Resolve(filepath.Join(home, "missing", "nested", "item"), home)
	if err != nil || resolved != filepath.Join(canonical, "missing", "nested", "item") {
		t.Errorf("✗ unresolved destination: %q, %v", resolved, err)
	}

	if exists, err := Exists(filepath.Join(home, "missing")); err != nil || exists {
		t.Errorf("✗ resolution changed filesystem: %v, %v", exists, err)
	}

	if !t.Failed() {
		t.Log("✓ missing components preserve resolved parents")
	}
}

// TestHomeExpansion verifies invariant #2: Home expansion.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A leading tilde or tilde plus either slash expands; embedded tildes and other
// user names are preserved. Both separators use the native home directory path.
func TestHomeExpansion(t *testing.T) {
	home := t.TempDir()
	for _, testCase := range []struct{ input, path string }{
		{"~", home},
		{"~/item", filepath.Join(home, "item")},
		{`~\item`, filepath.Join(home, "item")},
		{"~someone", "~someone"},
		{"item~", "item~"},
	} {
		if expanded := ExpandHome(testCase.input, home); expanded != testCase.path {
			t.Errorf("✗ expansion %q: %q", testCase.input, expanded)
		}
	}

	if !t.Failed() {
		t.Log("✓ home expansion handles both separators")
	}
}

// TestFileParents verifies invariant #3: Directory parents.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A regular file directly above a destination or above missing parent components
// causes ErrPathResolve. Resolution preserves that file and creates nothing.
func TestFileParents(t *testing.T) {
	for _, suffix := range []string{"item", filepath.Join("missing", "nested", "item")} {
		t.Run(suffix, func(t *testing.T) {
			home := t.TempDir()

			parentPath := filepath.Join(home, "parent")
			if err := os.WriteFile(parentPath, []byte("retained contents"), 0o600); err != nil {
				t.Fatalf("💣 create file parent: %v", err)
			}

			resolvedPath, err := Resolve(filepath.Join(parentPath, suffix), home)
			if !errors.Is(err, errs.ErrPathResolve) || resolvedPath != "" {
				t.Errorf("✗ file parent accepted: %q, %v", resolvedPath, err)
			}

			contents, err := os.ReadFile(parentPath)
			if err != nil || string(contents) != "retained contents" {
				t.Errorf("✗ file parent changed: %q, %v", contents, err)
			}

			children, err := os.ReadDir(home)
			if err != nil || len(children) != 1 || children[0].Name() != "parent" {
				t.Errorf("✗ refused resolution changed directory: %v, %v", children, err)
			}

			if !t.Failed() {
				t.Log("✓ a file parent refuses resolution without filesystem changes")
			}
		})
	}

	if !t.Failed() {
		t.Log("✓ resolved parents must be directories")
	}
}

// TestResolveMove verifies invariant #4: Move targets.
// Test class: Expanded.
// Test layer: Coverage.
// Test kind: Permanent.
// What is under test:
// A file moved to an existing directory, or to a symbolic link that points to
// one, is received by the item of the file's name inside the real directory.
// A file moved to a free path or to the path of another file keeps that path.
// A directory, a symbolic link, and a missing source that move to an existing
// directory keep the directory's path. No case creates or changes an item.
func TestResolveMove(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	movingFile, movingDirectory, movingLink := filepath.Join(home, "deep", "notes.txt"), filepath.Join(home, "moving"), filepath.Join(home, "link")
	existingDirectory, directoryLink, otherFile := filepath.Join(home, "folder"), filepath.Join(home, "folder-link"), filepath.Join(home, "other.txt")

	for _, directory := range []string{filepath.Dir(movingFile), movingDirectory, existingDirectory} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatalf("💣 fixture directory: %v", err)
		}
	}

	for _, file := range []string{movingFile, otherFile} {
		if err := os.WriteFile(file, []byte("contents"), 0o600); err != nil {
			t.Fatalf("💣 fixture file: %v", err)
		}
	}

	for link, target := range map[string]string{movingLink: movingFile, directoryLink: existingDirectory} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("💣 fixture link: %v", err)
		}
	}

	for _, testCase := range []struct{ name, source, destination, target string }{
		{"file to directory", movingFile, existingDirectory, filepath.Join(existingDirectory, "notes.txt")},
		{"file to linked directory", movingFile, directoryLink, filepath.Join(existingDirectory, "notes.txt")},
		{"file to free path", movingFile, filepath.Join(home, "renamed.txt"), filepath.Join(home, "renamed.txt")},
		{"file to file", movingFile, otherFile, otherFile},
		{"directory to directory", movingDirectory, existingDirectory, existingDirectory},
		{"link to directory", movingLink, existingDirectory, existingDirectory},
		{"missing source", filepath.Join(home, "absent"), existingDirectory, existingDirectory},
	} {
		if target, err := ResolveMove(testCase.source, testCase.destination); err != nil || target != testCase.target {
			t.Errorf("✗ %s: %q, %v; want %q", testCase.name, target, err, testCase.target)
		}
	}

	if children, err := os.ReadDir(existingDirectory); err != nil || len(children) != 0 {
		t.Errorf("✗ choosing a target changed the directory: %v, %v", children, err)
	}

	if !t.Failed() {
		t.Log("✓ a file moved to a directory lands inside it under its own name")
	}
}
