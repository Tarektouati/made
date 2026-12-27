//go:build !unix

package testenv

import "testing"

// MkFIFO skips the test: syscall.Mkfifo only exists on unix systems.
func MkFIFO(t testing.TB, _ string) {
	t.Helper()
	t.Skip("FIFOs are only supported on unix")
}
