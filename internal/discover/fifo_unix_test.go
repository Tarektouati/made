//go:build unix

package discover

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tarektouati/made/internal/testenv"
)

// fifoDeadline is how long a Read of a FIFO whose writer is done may take.
const fifoDeadline = 10 * time.Second

type readResult struct {
	source string
	err    error
}

// startRead calls Read on an explicit path in a goroutine, so that a test can give up
// on it.
func startRead(path string) <-chan readResult {
	done := make(chan readResult, 1)
	go func() {
		source, _, err := Read(path, true, nil)
		done <- readResult{string(source), err}
	}()
	return done
}

// startWrite opens the FIFO at path, which waits for a reader, writes the parts with
// a pause between them, and closes it.
func startWrite(path string, pause time.Duration, parts ...string) <-chan error {
	done := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			done <- err
			return
		}
		for i, part := range parts {
			if i > 0 {
				time.Sleep(pause)
			}
			if _, err := f.WriteString(part); err != nil {
				_ = f.Close()
				done <- err
				return
			}
		}
		done <- f.Close()
	}()
	return done
}

// TestReadFIFOReachesEOF checks that Read sees the end of a FIFO when the writer
// closes it. macOS sometimes does not wake a blocked reader then. That race cannot be
// forced, so the test runs many short rounds: without the workaround about one
// run in four failed.
func TestReadFIFOReachesEOF(t *testing.T) {
	const content = "### hello\n"
	path := filepath.Join(t.TempDir(), "tasks.md")
	for round := range 2000 {
		testenv.MkFIFO(t, path)
		written := startWrite(path, 0, content)
		select {
		case r := <-startRead(path):
			if r.err != nil || r.source != content {
				t.Fatalf("round %d: Read(fifo) = %q, %v; want %q", round, r.source, r.err, content)
			}
		case <-time.After(fifoDeadline):
			t.Fatalf("round %d: Read(fifo) did not reach the end of the FIFO within %s", round, fifoDeadline)
		}
		if err := <-written; err != nil {
			t.Fatalf("round %d: write: %v", round, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

// TestReadFIFOWaitsForSlowWriter checks that a pause in the writes is not taken for
// the end of the FIFO.
func TestReadFIFOWaitsForSlowWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.md")
	testenv.MkFIFO(t, path)
	written := startWrite(path, 200*time.Millisecond, "", "first ", "second")
	select {
	case r := <-startRead(path):
		if r.err != nil || r.source != "first second" {
			t.Errorf("Read(fifo) = %q, %v; want %q", r.source, r.err, "first second")
		}
	case <-time.After(fifoDeadline):
		t.Fatalf("Read(fifo) did not reach the end of the FIFO within %s", fifoDeadline)
	}
	if err := <-written; err != nil {
		t.Errorf("write: %v", err)
	}
}

// TestReadFIFOWithNoWriterBlocks checks that Read waits for a writer, like cat.
func TestReadFIFOWithNoWriterBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.md")
	testenv.MkFIFO(t, path)
	read := startRead(path)
	select {
	case r := <-read:
		t.Fatalf("Read(fifo) = %q, %v with no writer; want it to wait", r.source, r.err)
	case <-time.After(200 * time.Millisecond):
	}
	written := startWrite(path, 0, "late")
	select {
	case r := <-read:
		if r.err != nil || r.source != "late" {
			t.Errorf("Read(fifo) = %q, %v; want %q", r.source, r.err, "late")
		}
	case <-time.After(fifoDeadline):
		t.Fatalf("Read(fifo) did not reach the end of the FIFO within %s", fifoDeadline)
	}
	if err := <-written; err != nil {
		t.Errorf("write: %v", err)
	}
}
