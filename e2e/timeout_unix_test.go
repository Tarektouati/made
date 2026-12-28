//go:build darwin || linux

package e2e

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Tarektouati/made/internal/testenv"
)

// TestTimeoutTearsDownTask runs hanging tasks with --timeout and stdin not a terminal,
// so each task has its own process group, and checks made's exit code and message, how
// long the teardown takes, and that nothing of the task is left. Each script writes the
// pids of its processes to "pids".
func TestTimeoutTearsDownTask(t *testing.T) {
	requireBash(t)
	const timeout = 2 * time.Second
	const message = "made: task \"hang\" timed out after 2s\n"
	tests := []struct {
		name     string
		script   string
		sig      syscall.Signal // sent to made sigAt after it starts, unless 0
		sigAt    time.Duration
		wantCode int
		// How long made may take to exit after the timeout; negative is before it.
		min, max time.Duration
		wantFile string // written by the task when it is asked to stop
	}{
		{name: "grandchild", wantCode: 124, max: 2 * time.Second,
			script: "bash -c 'sleep 300 & echo $! >> pids; wait' &\nwait"},
		{name: "child ignores TERM", wantCode: 124, min: killGrace, max: 10 * time.Second,
			script: "( trap '' TERM; exec sleep 300 ) &\necho $! >> pids\nwait"},
		{name: "everything ignores TERM", wantCode: 124, min: killGrace, max: 10 * time.Second,
			script: "trap '' TERM\necho $$ >> pids\nsleep 300 &\necho $! >> pids\nwait"},
		// It loops instead of using wait, which returns once SIGTERM kills the child: the
		// script could then end before its own SIGTERM arrives, without running the trap.
		{name: "handles TERM and exits 0", wantCode: 124, max: 2 * time.Second, wantFile: "clean",
			script: "trap 'echo ok > clean; exit 0' TERM\nsleep 300 &\necho $! >> pids\nwhile :; do sleep 0.05 || :; done"},
		{name: "SIGINT during the grace period", wantCode: 124, max: 2 * time.Second,
			sig: syscall.SIGINT, sigAt: timeout + 500*time.Millisecond,
			script: "trap '' TERM\nsleep 300 &\necho $! >> pids\nwait"},
		{name: "SIGTERM before the timeout", wantCode: 143, min: -timeout, max: 0,
			sig: syscall.SIGTERM, sigAt: time.Second,
			script: "sleep 300 &\necho $! >> pids\nwait"},
		// The teardown the signal started outlasts the timeout, which must neither cut
		// its grace period short nor change the exit code.
		{name: "timeout during a signal's grace period", wantCode: 143, min: time.Second, max: 10 * time.Second,
			sig: syscall.SIGTERM, sigAt: time.Second,
			script: "trap '' TERM\nsleep 300 &\necho $! >> pids\nwait"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := writeTasks(t, "Madefile.md", "### hang\n```bash\n"+tt.script+"\n```\n")
			var stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), madeBin, "--timeout", timeout.String(), "hang")
			cmd.Dir = dir
			cmd.Stderr = &stderr
			// A process that survives holds stderr open; do not wait for it.
			cmd.WaitDelay = time.Second

			begin := time.Now()
			if err := cmd.Start(); err != nil {
				t.Fatalf("start made: %v", err)
			}
			if tt.sig != 0 {
				time.Sleep(time.Until(begin.Add(tt.sigAt)))
				if err := cmd.Process.Signal(tt.sig); err != nil {
					t.Fatalf("send %v to made: %v", tt.sig, err)
				}
			}
			err := cmd.Wait()
			took := time.Since(begin) - timeout
			pids := testenv.ReadPids(t, filepath.Join(dir, "pids"))
			t.Cleanup(func() {
				for _, pid := range pids {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			})

			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != tt.wantCode {
				t.Errorf("made: err = %v, want exit code %d", err, tt.wantCode)
			}
			if took < tt.min || took > tt.max {
				t.Errorf("made exited %v after the timeout, want between %v and %v", took, tt.min, tt.max)
			}
			if got, want := strings.HasSuffix(stderr.String(), message), tt.wantCode == 124; got != want {
				t.Errorf("stderr = %q, want it to end with %q: %v", &stderr, message, want)
			}
			if tt.wantFile != "" {
				if _, err := os.Stat(filepath.Join(dir, tt.wantFile)); err != nil {
					t.Errorf("the task's TERM handler did not run: %v", err)
				}
			}
			checkGone(t, pids)
		})
	}
}
