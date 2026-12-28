// Package discover finds the task file made reads, checks that a Madefile found in a
// parent directory can be trusted, and reads it.
package discover

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Names are the task file names discovered without -f, highest priority first.
// They are matched exactly against directory entries, so case-insensitive filesystems
// behave like case-sensitive ones.
var Names = []string{"Madefile.md", "madefile.md", "MADEFILE.md"}

// MaxBytes is the largest task file made will read (discovery or -f).
const MaxBytes = 10 << 20 // 10 MiB

// File is the task file chosen by Resolve.
type File struct {
	Path       string   // path to read; a bare name when found in the current directory
	Explicit   bool     // given with -f rather than discovered
	FromParent bool     // discovered in a parent of the current directory
	Others     []string // other Madefile names found in the same directory, by priority
	Skipped    []Skipped
	Trusted    fs.FileInfo // for a parent Madefile, the file checkParentMadefile checked
}

// Skipped is a Madefile name present in a directory that could not be used.
type Skipped struct {
	Path string
	Err  error
}

// Resolve returns the task file to read. A non-empty file (given with -f) is used
// as is. Otherwise the nearest Madefile in the current directory or one of its parents
// is used (see findMadefile); if there is none, Resolve returns an error. The walk
// starts from the physical current directory, with symlinks resolved, and on unix
// stops after the home directory (see discoveryHome). Unusable candidates are
// reported in Skipped, also alongside the not-found error. A Madefile found in a
// parent directory must pass checkParentMadefile, or Resolve returns its
// *UntrustedError; the file it checked is returned in Trusted, for Read.
func Resolve(file string) (File, error) {
	if file != "" {
		return File{Path: file, Explicit: true}, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return File{}, fmt.Errorf("cannot determine current directory: %w", err)
	}
	start := cwd
	if physical, err := filepath.EvalSymlinks(cwd); err == nil {
		start = physical
	}
	dir, name, others, skipped, ok := findMadefile(start, discoveryHome())
	if !ok {
		return File{Skipped: skipped}, fmt.Errorf("no %s found in %s or its parents (use -f to choose a file, or made init to create one)", Names[0], start)
	}
	res := File{Path: name, Others: others, Skipped: skipped} // keep the short name when it's right here
	if dir != start {
		res.Path = filepath.Join(dir, name)
		res.FromParent = true
		trusted, err := checkParentMadefile(res.Path)
		if err != nil {
			return res, err
		}
		res.Trusted = trusted
	}
	return res, nil
}

// findMadefile walks from start upward and returns the first directory holding a
// regular file named exactly like one of Names, with the highest-priority
// name found and any other matching names in that directory. The walk stops after
// the first directory containing a .git entry (a directory, or a file for worktrees
// and submodules), or after stop when it is not empty, otherwise at the filesystem
// root. Names that are present but
// unusable (broken or looping symlinks, non-regular files, names that cannot be
// looked up because a directory cannot be searched), and directories that exist
// but cannot be listed, are returned in skipped, nearest first, and the walk goes
// on. A regular file that cannot be read is still returned, so the caller fails on
// it rather than running a parent's Madefile.
func findMadefile(start, stop string) (dir, name string, others []string, skipped []Skipped, ok bool) {
	for dir = start; ; {
		entries, err := os.ReadDir(dir)
		boundary := false
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			skipped = append(skipped, Skipped{dir, pathErrReason(err)})
		}
		if err == nil {
			present := map[string]bool{}
			for _, e := range entries {
				present[e.Name()] = true
			}
			boundary = present[".git"]
			for _, n := range Names {
				if !present[n] {
					continue
				}
				if err := checkMadefile(filepath.Join(dir, n)); err != nil {
					skipped = append(skipped, Skipped{filepath.Join(dir, n), err})
					continue
				}
				if name == "" {
					name = n
				} else {
					others = append(others, n)
				}
			}
			if name != "" {
				return dir, name, others, skipped, true
			}
		}
		parent := filepath.Dir(dir)
		if boundary || dir == stop || parent == dir {
			return "", "", nil, skipped, false
		}
		dir = parent
	}
}

// checkMadefile returns nil if path is a regular file (following symlinks), otherwise
// the reason it cannot be used, without the path.
func checkMadefile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if target, lerr := os.Readlink(path); lerr == nil {
				return fmt.Errorf("broken symlink to %s", target)
			}
		}
		return pathErrReason(err)
	}
	if !info.Mode().IsRegular() {
		return errNotRegular
	}
	return nil
}

// errNotRegular is checkMadefile's reason for an existing path that is not a regular file.
var errNotRegular = errors.New("not a regular file")

// pathErrReason returns the error inside a *fs.PathError, dropping the operation
// and path, or err itself otherwise.
func pathErrReason(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// Read reads a task file of at most MaxBytes. A discovered file must
// be a regular file, checked before it is opened, because opening a FIFO blocks. An
// explicit (-f) file may be anything readable but a directory, such as a pipe or
// /dev/stdin; a FIFO with no writer then blocks, like cat (see openedReader for how a
// pipe is read to its end on macOS). The size check is repeated while reading, because
// some files report a wrong size (0 for /proc files) or grow after the stat. regular
// reports whether the file read was a regular file. When trusted is not nil (a parent
// Madefile that passed checkParentMadefile), the file opened must be that same file, or
// Read fails with errChangedAfterCheck.
func Read(path string, explicit bool, trusted fs.FileInfo) (source []byte, regular bool, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if explicit && info.IsDir() {
		return nil, false, &fs.PathError{Op: "read", Path: path, Err: errIsDir}
	}
	if !explicit && !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Mode().IsRegular() && info.Size() > MaxBytes {
		return nil, false, fmt.Errorf("%s %w (%d bytes)", path, ErrTooLarge, MaxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	if info, err = f.Stat(); err != nil {
		return nil, false, err
	}
	if trusted != nil && !os.SameFile(trusted, info) {
		return nil, false, errChangedAfterCheck
	}
	regular = info.Mode().IsRegular()
	if !explicit && !regular {
		return nil, false, fmt.Errorf("%s is not a regular file", path)
	}
	r, done := openedReader(f, info)
	defer done()
	source, err = readLimited(r, path)
	return source, regular, err
}

// errChangedAfterCheck is Read's reason for a parent Madefile that is no
// longer the file checkParentMadefile checked.
var errChangedAfterCheck = errors.New("it was replaced after its owner and mode were checked")

// errIsDir is Read's reason for an explicit path that is a directory.
var errIsDir = errors.New("is a directory")

// readLimited reads r to the end, or fails with ErrTooLarge once it passes
// MaxBytes.
func readLimited(r io.Reader, path string) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBytes {
		return nil, fmt.Errorf("%s %w (%d bytes)", path, ErrTooLarge, MaxBytes)
	}
	return b, nil
}

// ErrTooLarge is wrapped by Read for a file over MaxBytes.
var ErrTooLarge = errors.New("exceeds maximum size")
