//go:build unix

package main

import (
	"io"
	"os"
	"syscall"
	"testing"
	"time"
)

// feedFIFO writes content to the FIFO at path from a goroutine, once a reader opens
// it. Write errors are ignored: the reader may stop early. At cleanup, a writer still
// waiting for a reader is released by a reader that drains the pipe until the writer
// is done (closing it at once would leave the writer blocked on macOS).
func feedFIFO(t *testing.T, path string, content []byte) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		_, _ = f.Write(content)
		_ = f.Close()
	}()
	t.Cleanup(func() {
		r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			<-done
			return
		}
		for {
			select {
			case <-done:
				_ = r.Close()
				return
			default:
				_, _ = io.Copy(io.Discard, r)
				time.Sleep(10 * time.Millisecond)
			}
		}
	})
}
