//go:build !darwin

package discover

import (
	"io"
	"io/fs"
	"os"
)

// openedReader returns f itself: only macOS needs another way to read a FIFO.
func openedReader(f *os.File, _ fs.FileInfo) (r io.Reader, done func()) {
	return f, func() {}
}
