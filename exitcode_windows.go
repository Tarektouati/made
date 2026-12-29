//go:build windows

package main

import (
	"os/exec"

	"golang.org/x/sys/windows"
)

// taskExitCode is the exit status made reports for a failed task: the task's exit
// code, or 130 (128+SIGINT, as on Unix) when Ctrl-C ended it. The console sends Ctrl-C to
// the task as well as to made, so the task can be gone before made sees the signal.
func taskExitCode(err *exec.ExitError) int {
	code := err.ExitCode()
	// The status is unsigned but code is an int, so it is negative on 32-bit Windows.
	if uint32(code) == uint32(windows.STATUS_CONTROL_C_EXIT) {
		return 130
	}
	return code
}
