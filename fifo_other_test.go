//go:build !unix

package main

import "testing"

// feedFIFO skips the test, like testenv.MkFIFO.
func feedFIFO(t *testing.T, _ string, _ []byte) {
	t.Helper()
	t.Skip("FIFOs are only supported on unix")
}
