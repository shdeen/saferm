package filesystem

// Invariants tested:
//  1. Unusual move targets: A file moved to a link that points nowhere, to a link that points to a file, or to a directory through a link keeps the rule that only an existing directory receives the file inside it, under the file's exact name.
//  2. Same-file transfers: A transfer between two paths that name the same file is refused as an overlap, whether or not an occupied destination is allowed.
//  3. Respelled ancestors: A transfer of a directory to a path beneath itself, or onto a directory that holds it, is refused as an overlap when the path reaches that directory under another name.
//  4. Literal path components: Resolving a linked parent preserves the final component and creates nothing.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shdeen/saferm/internal/errs"
)

// TestResolveMoveEdges verifies invariant #1: Unusual move targets.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A file whose name holds spaces and non-ASCII letters, moved to a directory,
// is received by the item of exactly that name inside it. The same file moved
// to a symbolic link that points nowhere, or that points to a file, keeps the
// link's own path. Moved to a directory that is reached through a link in a
// parent, it is received inside the real directory.
func TestResolveMoveEdges(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	movingFile, otherFile := filepath.Join(home, "été notes final.txt"), filepath.Join(home, "other.txt")
	realParent, parentLink := filepath.Join(home, "real"), filepath.Join(home, "parent-link")
	danglingLink, fileLink := filepath.Join(home, "dangling"), filepath.Join(home, "file-link")

	if err := os.MkdirAll(filepath.Join(realParent, "folder"), 0o700); err != nil {
		t.Fatalf("💣 fixture directory: %v", err)
	}

	for _, file := range []string{movingFile, otherFile} {
		if err := os.WriteFile(file, []byte("contents"), 0o600); err != nil {
			t.Fatalf("💣 fixture file: %v", err)
		}
	}

	for link, target := range map[string]string{parentLink: realParent, danglingLink: filepath.Join(home, "absent"), fileLink: otherFile} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("💣 fixture link: %v", err)
		}
	}

	for _, testCase := range []struct{ name, destination, target string }{
		{"directory", realParent, filepath.Join(realParent, filepath.Base(movingFile))},
		{"dangling link", danglingLink, danglingLink},
		{"link to file", fileLink, fileLink},
		{"directory through a linked parent", filepath.Join(parentLink, "folder"), filepath.Join(realParent, "folder", filepath.Base(movingFile))},
	} {
		if target, err := ResolveMove(movingFile, testCase.destination); err != nil || target != testCase.target {
			t.Errorf("✗ %s: %q, %v; want %q", testCase.name, target, err, testCase.target)
		}
	}

	if !t.Failed() {
		t.Log("✓ only an existing directory receives a moved file inside it")
	}
}

// TestSameFileTransfer verifies invariant #2: Same-file transfers.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A file and a hard link to it are two paths to one file. A transfer check
// from either to the other returns the overlap error, with an occupied
// destination allowed and without. On a volume that ignores letter case, a
// check from a file to another spelling of its own name returns the same
// error. A check from the file to a different occupied file returns the
// overlap error in no case.
func TestSameFileTransfer(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	original, alias, different := filepath.Join(home, "Quarterly.txt"), filepath.Join(home, "alias.txt"), filepath.Join(home, "different.txt")
	for _, file := range []string{original, different} {
		if err := os.WriteFile(file, []byte("contents"), 0o600); err != nil {
			t.Fatalf("💣 fixture file: %v", err)
		}
	}

	if err := os.Link(original, alias); err != nil {
		t.Fatalf("💣 fixture hard link: %v", err)
	}

	sameFiles := [][2]string{{original, alias}, {alias, original}}

	respelled := filepath.Join(home, "quarterly.txt")
	if _, err := os.Lstat(respelled); err == nil {
		sameFiles = append(sameFiles, [2]string{original, respelled})
	}

	for _, allowOccupied := range []bool{false, true} {
		for _, paths := range sameFiles {
			if _, err := CheckTransfer(paths[0], paths[1], allowOccupied); !errors.Is(err, errs.ErrFileOverlap) {
				t.Errorf("✗ %q to %q, occupied allowed %t: %v", paths[0], paths[1], allowOccupied, err)
			}
		}

		if _, err := CheckTransfer(original, different, allowOccupied); errors.Is(err, errs.ErrFileOverlap) || (err == nil) != allowOccupied {
			t.Errorf("✗ different files, occupied allowed %t: %v", allowOccupied, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ two paths to one file are an overlap")
	}
}

// TestRespelledAncestors verifies invariant #3: Respelled ancestors.
// Test class: Expanded.
// Test layer: Hardening/adversarial.
// Test kind: Permanent.
// What is under test:
// A directory holds an occupied child directory. The directory is also
// reachable through a symbolic link and, on a volume that ignores letter case,
// through another spelling of its name. A transfer check from the directory to
// its child reached under either other name returns the overlap error, with an
// occupied destination allowed and without, and so does a check to an absent
// path beneath that child. A check from the child to the other spelling of the
// directory returns the same error. A check from the directory to a child of a
// different directory returns the overlap error in no case.
func TestRespelledAncestors(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("💣 fixture home: %v", err)
	}

	projects, unrelated := filepath.Join(home, "Projects"), filepath.Join(home, "Unrelated")
	for _, directory := range []string{filepath.Join(projects, "child"), filepath.Join(unrelated, "child")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("💣 fixture directory: %v", err)
		}
	}

	otherNames := make([]string, 0, 2)

	if linked := filepath.Join(home, "linked"); os.Symlink(projects, linked) == nil {
		otherNames = append(otherNames, linked)
	}

	respelled := filepath.Join(home, "projects")
	if _, err := os.Lstat(respelled); err == nil {
		otherNames = append(otherNames, respelled)

		for _, allowOccupied := range []bool{false, true} {
			if _, err := CheckTransfer(filepath.Join(projects, "child"), respelled, allowOccupied); !errors.Is(err, errs.ErrFileOverlap) {
				t.Errorf("✗ child to the respelled directory that holds it, occupied allowed %t: %v", allowOccupied, err)
			}
		}
	}

	if len(otherNames) == 0 {
		t.Fatal("💣 the directory has no other name on this volume")
	}

	for _, allowOccupied := range []bool{false, true} {
		for _, otherName := range otherNames {
			for _, destination := range []string{filepath.Join(otherName, "child"), filepath.Join(otherName, "child", "absent", "deeper")} {
				if _, err := CheckTransfer(projects, destination, allowOccupied); !errors.Is(err, errs.ErrFileOverlap) {
					t.Errorf("✗ directory to %q, occupied allowed %t: %v", destination, allowOccupied, err)
				}
			}
		}

		if _, err := CheckTransfer(projects, filepath.Join(unrelated, "child"), allowOccupied); errors.Is(err, errs.ErrFileOverlap) || (err == nil) != allowOccupied {
			t.Errorf("✗ child of a different directory, occupied allowed %t: %v", allowOccupied, err)
		}
	}

	if !t.Failed() {
		t.Log("✓ a directory reached under another name still overlaps its own contents")
	}
}

// FuzzResolvePath checks invariant #4: Literal path components.
// Test class: Expanded.
// Test layer: Fuzzing.
// Test kind: Permanent.
// What is under test:
// Arbitrary portable filename components, including spaces, braces, and dollar
// signs, remain unchanged after resolving a symbolic parent. No item is created.
func FuzzResolvePath(f *testing.F) {
	for _, component := range []string{"document", "$&{{.Path}}", "a b", "été", "..", "trailing "} {
		f.Add(component)
	}

	f.Fuzz(func(t *testing.T, component string) {
		if len(component) > 128 || !utf8.ValidString(component) || strings.ContainsAny(component, "/\\:*?\"<>|") {
			return
		}

		for _, character := range component {
			if character < ' ' {
				return
			}
		}

		home := t.TempDir()

		canonicalHome, err := filepath.EvalSymlinks(home)
		if err != nil {
			t.Fatalf("💣 canonical directory: %v", err)
		}

		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(home, alias); err != nil {
			t.Fatalf("💣 linked parent: %v", err)
		}

		fileName := "item-" + component + ".txt"

		resolvedPath, err := Resolve(filepath.Join(alias, fileName), home)
		if err != nil || resolvedPath != filepath.Join(canonicalHome, fileName) {
			t.Errorf("✗ final component changed: %q, %v", resolvedPath, err)
		}

		children, err := os.ReadDir(home)
		if err != nil || len(children) != 0 {
			t.Errorf("✗ resolution changed directory: %v, %v", children, err)
		}

		if !t.Failed() {
			t.Log("✓ resolving a linked parent preserves the final component without changes")
		}
	})
}
