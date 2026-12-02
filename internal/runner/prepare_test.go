package runner

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/Tarektouati/made/internal/task"
)

// TestPrepareErrors checks that Prepare refuses, with Run's own errors, every task Run
// refuses before starting a process.
func TestPrepareErrors(t *testing.T) {
	tests := []struct {
		name string
		t    task.Task
		want string
	}{
		{"unsupported", task.Task{Name: "x", Lang: "cobol", Script: "x"}, `unsupported language "cobol"`},
		{"empty", task.Task{Name: "x", Script: " \n\t"}, `task "x" has an empty code block`},
		{"nul", task.Task{Name: "x", Script: "echo\n\x00"}, `task "x": script contains a NUL byte (line 2 of the script)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, perr := Prepare(tt.t, "", nil)
			if perr == nil || !strings.Contains(perr.Error(), tt.want) {
				t.Fatalf("Prepare = %v, want an error containing %q", perr, tt.want)
			}
			rerr := Run(t.Context(), nil, tt.t, "", nil)
			if rerr == nil || rerr.Error() != perr.Error() {
				t.Errorf("Run = %v, want Prepare's error %v", rerr, perr)
			}
		})
	}
}

// TestPrepareNotFound checks that a missing interpreter gives Run's *InterpreterError.
func TestPrepareNotFound(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	tk := task.Task{Name: "py", Lang: "python", Script: "pass"}
	_, err := Prepare(tk, "", nil)
	var ie *InterpreterError
	if !errors.As(err, &ie) || !errors.Is(err, exec.ErrNotFound) || ie.ExitCode() != 127 {
		t.Fatalf("Prepare = %v, want an *InterpreterError wrapping exec.ErrNotFound with exit code 127", err)
	}
	if rerr := Run(t.Context(), nil, tk, "", nil); rerr == nil || rerr.Error() != err.Error() {
		t.Errorf("Run = %v, want Prepare's error %v", rerr, err)
	}
}
