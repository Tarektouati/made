package testenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MkTree creates root/<path> for each path: a trailing "/" makes a directory,
// anything else an empty file (parent directories are created as needed).
func MkTree(t testing.TB, root string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(root, filepath.FromSlash(p))
		if strings.HasSuffix(p, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// MkSymlink creates a symlink at link pointing to target.
func MkSymlink(t testing.TB, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// RequireCaseSensitiveFS skips the test when dir's filesystem folds case, where
// Madefile.md and madefile.md cannot coexist.
func RequireCaseSensitiveFS(t testing.TB, dir string) {
	t.Helper()
	MkTree(t, dir, "case-probe")
	if _, err := os.Stat(filepath.Join(dir, "CASE-PROBE")); err == nil {
		t.Skip("case-insensitive filesystem; skipping")
	}
}
