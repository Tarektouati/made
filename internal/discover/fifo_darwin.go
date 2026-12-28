package discover

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// The wait between two reads of an empty pipe doubles from fifoMinWait to fifoMaxWait.
// Data ends a wait early; the end of the pipe does not, so it is noticed up to
// fifoMaxWait late.
const (
	fifoMinWait = time.Millisecond
	fifoMaxWait = 50 * time.Millisecond
)

// openedReader returns the reader to use for f, an opened file described by info, and
// a function to call when done with it. For a pipe the reader never blocks in read(2):
// macOS sometimes does not wake a blocked reader when the last writer closes a named
// pipe, although a new read then reports the end. poll(2) does not report the end
// either, so the reader polls with a timeout and reads again. Anonymous pipes have not
// shown the problem, but a named pipe deleted after it was opened has, and its link
// count is 0 like theirs, so every pipe is read this way.
//
// O_NONBLOCK is shared with every process that has the same open file (made -f
// /dev/stdin), so done restores it. It stays set if made is killed before that.
func openedReader(f *os.File, info fs.FileInfo) (r io.Reader, done func()) {
	done = func() {}
	if info.Mode()&fs.ModeNamedPipe == 0 {
		return f, done
	}
	fd := f.Fd()
	flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
	if err != nil {
		return f, done
	}
	if flags&unix.O_NONBLOCK == 0 {
		if _, err := unix.FcntlInt(fd, unix.F_SETFL, flags|unix.O_NONBLOCK); err != nil {
			return f, done
		}
		done = func() { _, _ = unix.FcntlInt(fd, unix.F_SETFL, flags) }
	}
	return fifoReader{f}, done
}

// fifoReader reads a pipe in non-blocking mode, waiting while it is empty and still
// has a writer.
type fifoReader struct{ f *os.File }

func (r fifoReader) Read(b []byte) (int, error) {
	for wait := fifoMinWait; ; wait = min(2*wait, fifoMaxWait) {
		n, err := r.f.Read(b)
		if !errors.Is(err, unix.EAGAIN) {
			return n, err
		}
		fds := []unix.PollFd{{Fd: int32(r.f.Fd()), Events: unix.POLLIN}}
		if _, err := unix.Poll(fds, int(wait.Milliseconds())); err != nil && !errors.Is(err, unix.EINTR) {
			return 0, &fs.PathError{Op: "poll", Path: r.f.Name(), Err: err}
		}
	}
}
