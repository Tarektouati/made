//go:build !windows

package runner

import (
	"errors"
	"strings"
	"testing"

	"github.com/Tarektouati/made/internal/task"
)

// TestRunEnvKeepsPWD checks that PWD is the task's directory with variables given to Run
// too: os/exec sets it by itself only while Cmd.Env is nil. perl shows it as received,
// where a shell would correct it.
func TestRunEnvKeepsPWD(t *testing.T) {
	requireCmd(t, "perl")
	dir := t.TempDir()
	tk := task.Task{Name: "t", Lang: "perl", Script: `exit($ENV{PWD} eq $ARGV[0] ? 0 : 1)`}
	for _, env := range [][]string{nil, {"MADE_TEST_NEW=1"}, {"PWD=/file"}} {
		if err := Run(t.Context(), nil, tk, dir, []string{dir}, env...); err != nil {
			t.Errorf("env %q: PWD is not the task's directory: %v", env, err)
		}
	}
}

// TestArgLimitCountsEnv checks that an ArgLimitError counts the variables given to Run,
// and does not show them.
func TestArgLimitCountsEnv(t *testing.T) {
	requireCmd(t, "bash")
	const size = 4 << 20
	tk := task.Task{Name: "s", Script: "echo ok"}
	err := Run(t.Context(), nil, tk, "", nil, "MADE_TEST_BIG_ENV="+strings.Repeat("e", size))
	wantArgLimit(t, err, []string{"arguments plus environment are too large"}, []string{"eeee", "MADE_TEST_BIG_ENV"})
	var ae *ArgLimitError
	if errors.As(err, &ae) && ae.EnvLen < size {
		t.Errorf("EnvLen = %d, want at least the %d bytes given to Run", ae.EnvLen, size)
	}
}
