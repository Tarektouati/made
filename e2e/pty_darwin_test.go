package e2e

import (
	"bytes"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openPTY opens a new pseudo-terminal pair and returns its master and slave ends.
func openPTY() (master, slave *os.File, err error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	master = os.NewFile(uintptr(fd), "/dev/ptmx")
	if err = unix.IoctlSetInt(fd, unix.TIOCPTYGRANT, 0); err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	if err = unix.IoctlSetInt(fd, unix.TIOCPTYUNLK, 0); err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	// TIOCPTYGNAME fills a 128-byte buffer with the slave's NUL-terminated path.
	// x/sys has no wrapper for it, so pass the buffer's address as IoctlSetInt's
	// integer argument. Pin it: Go only keeps such a buffer from moving (as when the
	// stack grows) for direct syscalls, not for an ordinary function like this one.
	var name [128]byte
	var pin runtime.Pinner
	pin.Pin(&name)
	defer pin.Unpin()
	if err = unix.IoctlSetInt(fd, unix.TIOCPTYGNAME, int(uintptr(unsafe.Pointer(&name)))); err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	path := string(name[:bytes.IndexByte(name[:], 0)])
	slave, err = os.OpenFile(path, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}
