//go:build windows

package main

import (
	"errors"
	"os/exec"
	"testing"
)

// TestTaskExitCodeControlC checks that the status Windows gives a process ended by
// Ctrl-C is reported as 130, and any other status unchanged. The tasks exit with the
// status themselves: no signal is sent.
func TestTaskExitCodeControlC(t *testing.T) {
	for _, tt := range []struct {
		name, arg string // arg is the status as the signed number cmd's exit takes
		want      uint32
	}{
		{"STATUS_CONTROL_C_EXIT", "-1073741510", 130},
		{"STATUS_ACCESS_VIOLATION", "-1073741819", 0xC0000005},
		{"exit 3", "3", 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := exec.CommandContext(t.Context(), "cmd", "/c", "exit", tt.arg).Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("cmd /c exit %s: err = %v (%T), want an *exec.ExitError", tt.arg, err, err)
			}
			if got := uint32(taskExitCode(exitErr)); got != tt.want {
				t.Errorf("taskExitCode = %#x, want %#x", got, tt.want)
			}
		})
	}
}
