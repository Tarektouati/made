package discover

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Tarektouati/made/internal/testenv"
)

// TestReadFIFORestoresFlags checks that reading a FIFO through /dev/fd, which shares
// its status flags with whoever else holds it, leaves those flags as they were.
func TestReadFIFORestoresFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.md")
	testenv.MkFIFO(t, path)
	written := startWrite(path, 200*time.Millisecond, "a", "b")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	before, err := unix.FcntlInt(f.Fd(), unix.F_GETFL, 0)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-startRead(fmt.Sprintf("/dev/fd/%d", f.Fd())):
		if r.err != nil || r.source != "ab" {
			t.Errorf("Read(/dev/fd) = %q, %v; want %q", r.source, r.err, "ab")
		}
	case <-time.After(fifoDeadline):
		t.Fatalf("Read(/dev/fd) did not reach the end of the FIFO within %s", fifoDeadline)
	}
	if err = <-written; err != nil {
		t.Errorf("write: %v", err)
	}
	after, err := unix.FcntlInt(f.Fd(), unix.F_GETFL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("status flags after Read = %#x, want %#x as before", after, before)
	}
}

// TestOpenedReader checks that every kind of pipe is read in non-blocking mode until
// done is called, and that a regular file is left alone. A blocking read can miss the
// end of a FIFO, but only sometimes, so reading one would not show the difference.
func TestOpenedReader(t *testing.T) {
	// O_RDWR opens a FIFO without waiting for a writer. Nothing is read.
	openFIFO := func(t *testing.T) *os.File {
		t.Helper()
		path := filepath.Join(t.TempDir(), "tasks.md")
		testenv.MkFIFO(t, path)
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	tests := []struct {
		name string
		pipe bool
		open func(t *testing.T) *os.File
	}{
		{"named FIFO", true, openFIFO},
		{"deleted FIFO", true, func(t *testing.T) *os.File {
			f := openFIFO(t)
			if err := os.Remove(f.Name()); err != nil {
				t.Fatal(err)
			}
			return f
		}},
		{"anonymous pipe", true, func(t *testing.T) *os.File {
			var fds [2]int // not os.Pipe, which sets O_NONBLOCK itself
			if err := unix.Pipe(fds[:]); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = unix.Close(fds[1]) })
			return os.NewFile(uintptr(fds[0]), "pipe")
		}},
		{"regular file", false, func(t *testing.T) *os.File {
			f, err := os.Create(filepath.Join(t.TempDir(), "tasks.md"))
			if err != nil {
				t.Fatal(err)
			}
			return f
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.open(t)
			defer func() { _ = f.Close() }()
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			checkNonblock := func(when string, want bool) {
				t.Helper()
				flags, err := unix.FcntlInt(f.Fd(), unix.F_GETFL, 0)
				if err != nil {
					t.Fatal(err)
				}
				if got := flags&unix.O_NONBLOCK != 0; got != want {
					t.Errorf("O_NONBLOCK %s = %t, want %t", when, got, want)
				}
			}
			checkNonblock("before openedReader", false)
			r, done := openedReader(f, info)
			if _, ok := r.(fifoReader); ok != tt.pipe {
				t.Errorf("openedReader returned a %T, want a fifoReader: %t", r, tt.pipe)
			}
			checkNonblock("until done", tt.pipe)
			done()
			checkNonblock("after done", false)
		})
	}
}
