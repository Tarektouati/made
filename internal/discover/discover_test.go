package discover

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tarektouati/made/internal/testenv"
)

func TestFindMadefile(t *testing.T) {
	// Every tree has .git at its root so the walk never leaves the temp dir.
	tests := []struct {
		name        string
		paths       []string
		start       string // relative to the temp root
		wantDir     string // relative to the temp root
		wantName    string
		wantOK      bool
		wantSkipped []string // relative to the temp root
	}{
		{"in start", []string{".git/", "Madefile.md"}, ".", ".", "Madefile.md", true, nil},
		{"in ancestor", []string{".git/", "Madefile.md", "a/b/"}, "a/b", ".", "Madefile.md", true, nil},
		{"nearest wins", []string{".git/", "Madefile.md", "a/Madefile.md", "a/b/"}, "a/b", "a", "Madefile.md", true, nil},
		{"lowercase name", []string{".git/", "a/madefile.md"}, "a", "a", "madefile.md", true, nil},
		{"uppercase name", []string{".git/", "a/MADEFILE.md"}, "a", "a", "MADEFILE.md", true, nil},
		{"other case is not a match", []string{".git/", "MadeFile.md"}, ".", "", "", false, nil},
		{"README is ignored", []string{".git/", "README.md"}, ".", "", "", false, nil},
		{"directory named Madefile.md is skipped", []string{".git/", "Madefile.md", "a/Madefile.md/"}, "a", ".", "Madefile.md", true, []string{"a/Madefile.md"}},
		{"stops at .git directory", []string{"Madefile.md", "repo/.git/", "repo/sub/"}, "repo/sub", "", "", false, nil},
		{"stops at .git file", []string{"Madefile.md", "repo/.git", "repo/sub/"}, "repo/sub", "", "", false, nil},
		{"boundary dir is checked", []string{"Madefile.md", "repo/.git/", "repo/Madefile.md", "repo/sub/"}, "repo/sub", "repo", "Madefile.md", true, nil},
		{"not found", []string{".git/", "a/b/"}, "a/b", "", "", false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			testenv.MkTree(t, root, tt.paths...)
			dir, name, others, skipped, ok := findMadefile(filepath.Join(root, filepath.FromSlash(tt.start)), "")
			wantDir := ""
			if tt.wantOK {
				wantDir = filepath.Join(root, filepath.FromSlash(tt.wantDir))
			}
			if dir != wantDir || name != tt.wantName || ok != tt.wantOK || len(others) != 0 {
				t.Errorf("findMadefile = (%q, %q, %q, %v), want (%q, %q, [], %v)",
					dir, name, others, ok, wantDir, tt.wantName, tt.wantOK)
			}
			var gotSkipped, wantSkipped []string
			for _, s := range skipped {
				gotSkipped = append(gotSkipped, s.Path)
			}
			for _, p := range tt.wantSkipped {
				wantSkipped = append(wantSkipped, filepath.Join(root, filepath.FromSlash(p)))
			}
			if !slices.Equal(gotSkipped, wantSkipped) {
				t.Errorf("findMadefile skipped = %q, want %q", gotSkipped, wantSkipped)
			}
		})
	}
}

func TestFindMadefileSkipsUnusable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks and FIFOs need Unix")
	}
	tests := []struct {
		name       string
		rootFile   bool                         // root holds a valid Madefile.md
		bad        func(t *testing.T, a string) // makes a/Madefile.md unusable
		wantPath   string                       // the skipped path, relative to a
		wantReason string
	}{
		{"symlink loop", true, func(t *testing.T, a string) {
			testenv.MkSymlink(t, "Madefile.md", filepath.Join(a, "Madefile.md"))
		}, "Madefile.md", "too many levels"},
		{"broken symlink", true, func(t *testing.T, a string) {
			testenv.MkSymlink(t, "missing.md", filepath.Join(a, "Madefile.md"))
		}, "Madefile.md", "broken symlink to missing.md"},
		{"unsearchable directory", true, func(t *testing.T, a string) {
			testenv.MkTree(t, a, "Madefile.md")
			chmodDir(t, a, 0o644)
		}, "Madefile.md", "permission denied"},
		{"unlistable directory", true, func(t *testing.T, a string) {
			testenv.MkTree(t, a, "Madefile.md")
			chmodDir(t, a, 0o311)
		}, ".", "permission denied"},
		{"fifo", true, func(t *testing.T, a string) {
			testenv.MkFIFO(t, filepath.Join(a, "Madefile.md"))
		}, "Madefile.md", "not a regular file"},
		{"no fallback", false, func(t *testing.T, a string) {
			testenv.MkSymlink(t, "missing.md", filepath.Join(a, "Madefile.md"))
		}, "Madefile.md", "broken symlink to missing.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			testenv.MkTree(t, root, ".git/", "a/")
			if tt.rootFile {
				testenv.MkTree(t, root, "Madefile.md")
			}
			a := filepath.Join(root, "a")
			tt.bad(t, a)
			dir, name, _, skipped, ok := findMadefile(a, "")
			if tt.rootFile && (!ok || dir != root || name != "Madefile.md") {
				t.Errorf("findMadefile = (%q, %q, %v), want (%q, %q, true)", dir, name, ok, root, "Madefile.md")
			}
			if !tt.rootFile && ok {
				t.Errorf("findMadefile = (%q, %q, true), want not found", dir, name)
			}
			wantPath := filepath.Join(a, tt.wantPath)
			if len(skipped) != 1 || skipped[0].Path != wantPath || !strings.Contains(skipped[0].Err.Error(), tt.wantReason) {
				t.Errorf("findMadefile skipped = %+v, want one entry for %q containing %q", skipped, wantPath, tt.wantReason)
			}
		})
	}
}

// TestFindMadefileWalksToRoot checks that without a .git the walk goes past the
// start's parents. It cannot assert "not found" without controlling "/".
func TestFindMadefileWalksToRoot(t *testing.T) {
	root := t.TempDir()
	testenv.MkTree(t, root, "Madefile.md", "a/b/c/")
	dir, name, _, _, ok := findMadefile(filepath.Join(root, "a", "b", "c"), "")
	if !ok || dir != root || name != "Madefile.md" {
		t.Errorf("findMadefile = (%q, %q, %v), want (%q, %q, true)", dir, name, ok, root, "Madefile.md")
	}
}

func TestFindMadefilePriority(t *testing.T) {
	tests := []struct {
		name       string
		paths      []string
		wantName   string
		wantOthers []string
	}{
		{"all three", []string{"Madefile.md", "madefile.md", "MADEFILE.md"}, "Madefile.md", []string{"madefile.md", "MADEFILE.md"}},
		{"lower beats upper", []string{"madefile.md", "MADEFILE.md"}, "madefile.md", []string{"MADEFILE.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			testenv.RequireCaseSensitiveFS(t, root)
			testenv.MkTree(t, root, append([]string{".git/"}, tt.paths...)...)
			_, name, others, _, ok := findMadefile(root, "")
			if !ok || name != tt.wantName || strings.Join(others, ",") != strings.Join(tt.wantOthers, ",") {
				t.Errorf("findMadefile = (%q, %q, %v), want (%q, %q, true)", name, others, ok, tt.wantName, tt.wantOthers)
			}
		})
	}
}

func TestReadMadefileDiscoveryRejectsFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "Madefile.md")
	testenv.MkFIFO(t, fifo)
	done := make(chan error, 1)
	go func() {
		_, _, err := Read(fifo, false, nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("Read(fifo, false, nil) error = %v, want not a regular file", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read(fifo, false, nil) blocked on a FIFO")
	}
}

func TestReadMadefileRejectsOversize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.md")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(MaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err = Read(path, false, nil)
	if err == nil {
		t.Fatal("Read(oversize) = nil, want error")
	}
	if !strings.Contains(err.Error(), "exceeds maximum size") {
		t.Errorf("Read error = %q, want mentions maximum size", err)
	}
}

func TestResolveFileExplicitIsUnchanged(t *testing.T) {
	t.Chdir(t.TempDir())
	got, err := Resolve("some/tasks.md")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Path != "some/tasks.md" || got.FromParent || len(got.Others) != 0 {
		t.Errorf("Resolve = %+v, want path %q only", got, "some/tasks.md")
	}
}

func TestResolveFileInCwdKeepsShortName(t *testing.T) {
	dir := t.TempDir()
	testenv.MkTree(t, dir, ".git/", "Madefile.md")
	t.Chdir(dir)
	got, err := Resolve("")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Path != "Madefile.md" || got.FromParent {
		t.Errorf("Resolve = %+v, want path %q, fromParent false", got, "Madefile.md")
	}
}

func TestResolveFileFromParent(t *testing.T) {
	dir := t.TempDir()
	testenv.MkTree(t, dir, ".git/", "Madefile.md", "a/")
	t.Chdir(filepath.Join(dir, "a"))
	got, err := Resolve("")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	// t.TempDir may sit behind a symlink (/var -> /private/var on macOS) that
	// Resolve resolves.
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(physical, "Madefile.md")
	if got.Path != want || !got.FromParent {
		t.Errorf("Resolve = %+v, want path %q, fromParent true", got, want)
	}
}

func TestResolveFileThroughSymlinkedCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need Unix")
	}
	tests := []struct {
		name           string
		target         string // of sd/link, relative to sd
		wantFromParent bool
	}{
		{"link below the Madefile", "real/deep", true},
		{"link to the Madefile's directory", "real", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			testenv.MkTree(t, root, ".git/", "sd/real/Madefile.md", "sd/real/deep/")
			link := filepath.Join(root, "sd", "link")
			testenv.MkSymlink(t, filepath.FromSlash(tt.target), link)
			t.Chdir(link) // sets $PWD to the logical path, like a shell's cd
			got, err := Resolve("")
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			want := "Madefile.md"
			if tt.wantFromParent {
				physical, err := filepath.EvalSymlinks(filepath.Join(root, "sd", "real"))
				if err != nil {
					t.Fatal(err)
				}
				want = filepath.Join(physical, "Madefile.md")
			}
			if got.Path != want || got.FromParent != tt.wantFromParent {
				t.Errorf("Resolve = %+v, want path %q, fromParent %v", got, want, tt.wantFromParent)
			}
		})
	}
}

func TestResolveFileDuplicateOthers(t *testing.T) {
	dir := t.TempDir()
	testenv.RequireCaseSensitiveFS(t, dir)
	testenv.MkTree(t, dir, ".git/", "Madefile.md", "madefile.md")
	t.Chdir(dir)
	got, err := Resolve("")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Path != "Madefile.md" || strings.Join(got.Others, ",") != "madefile.md" {
		t.Errorf("Resolve = %+v, want path %q, others [madefile.md]", got, "Madefile.md")
	}
}

func TestResolveFileNotFound(t *testing.T) {
	dir := t.TempDir()
	testenv.MkTree(t, dir, ".git/", "README.md")
	t.Chdir(dir)
	_, err := Resolve("")
	if err == nil {
		t.Fatal("Resolve: want error, got nil")
	}
	physical, err2 := filepath.EvalSymlinks(dir)
	if err2 != nil {
		t.Fatal(err2)
	}
	for _, want := range []string{"no Madefile.md found in " + physical + " or its parents", "use -f", "made init"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to contain %q", err, want)
		}
	}
}

// TestResolveFileNotFoundThroughSymlinkedCwd checks the error names the directory the
// search started from, not the symlink the shell cd'd through: the Madefile next to
// the link must not be found, and the message must not point there.
func TestResolveFileNotFoundThroughSymlinkedCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need Unix")
	}
	root := t.TempDir()
	testenv.MkTree(t, root, "sd/Madefile.md", "other/.git/", "other/real/deep/")
	link := filepath.Join(root, "sd", "link")
	testenv.MkSymlink(t, filepath.Join("..", "other", "real", "deep"), link)
	t.Chdir(link)
	_, err := Resolve("")
	if err == nil {
		t.Fatal("Resolve: want error, got nil")
	}
	physical, err2 := filepath.EvalSymlinks(filepath.Join(root, "other", "real", "deep"))
	if err2 != nil {
		t.Fatal(err2)
	}
	want := "no Madefile.md found in " + physical + " or its parents"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
}

func TestReadLimited(t *testing.T) {
	if _, err := readLimited(endlessReader{}, "x.md"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("readLimited(endless) error = %v, want ErrTooLarge", err)
	}
	atCap := io.LimitReader(endlessReader{}, MaxBytes)
	if b, err := readLimited(atCap, "x.md"); err != nil || len(b) != MaxBytes {
		t.Errorf("readLimited(at cap) = %d bytes, %v; want %d bytes, nil", len(b), err, MaxBytes)
	}
}

// chmodDir sets dir's mode for the test and restores 0755 afterwards so t.TempDir
// can be removed. It skips the test as root, which ignores directory permissions.
func chmodDir(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// endlessReader returns zero bytes forever, like a /proc file that reports size 0.
type endlessReader struct{}

func (endlessReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
