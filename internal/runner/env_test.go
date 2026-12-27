package runner

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/Tarektouati/made/internal/task"
)

// TestRunEnv checks that the variables given to Run reach the task along with the
// inherited ones, and that an inherited variable wins, even an empty one.
func TestRunEnv(t *testing.T) {
	requireCmd(t, "bash")
	t.Setenv("MADE_TEST_SET", "inherited")
	t.Setenv("MADE_TEST_EMPTY", "")
	script := `[ "$MADE_TEST_NEW" = "a  b" ]
[ "$MADE_TEST_SET" = inherited ]
[ "${MADE_TEST_EMPTY-unset}" = "" ]`
	err := Run(t.Context(), nil, task.Task{Name: "t", Script: script}, "", nil,
		"MADE_TEST_NEW=a  b", "MADE_TEST_SET=file", "MADE_TEST_EMPTY=file")
	if err != nil {
		t.Errorf("Run: %v", err)
	}
	if v, ok := os.LookupEnv("MADE_TEST_NEW"); ok {
		t.Errorf("Run changed made's own environment: MADE_TEST_NEW=%q", v)
	}
}

// TestRunEnvIgnoredForLookup checks that a PATH given to Run does not choose the
// interpreter, whether or not made has a PATH of its own.
func TestRunEnvIgnoredForLookup(t *testing.T) {
	bin := t.TempDir()
	writeBins(t, bin, fakeBin{"bash", 0o755, "#!/bin/sh\n"}, fakeBin{"bash.exe", 0o755, ""})
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"set", "unset"} {
		if name == "unset" {
			if err := os.Unsetenv("PATH"); err != nil { // t.Setenv above restores it
				t.Fatal(err)
			}
		}
		err := Run(t.Context(), nil, task.Task{Name: "t", Script: "echo"}, "", nil, "PATH="+bin)
		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("made's PATH %s: Run = %v, want exec.ErrNotFound", name, err)
		}
	}
}
