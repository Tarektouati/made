package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/Tarektouati/made/internal/runner"
	"github.com/Tarektouati/made/internal/task"
)

// hangScript is a bash script that outlasts every timeout in these tests, but not by
// much. On Windows made kills only the interpreter it started, and Git Bash's bash.exe
// may run the script in a second bash, which then keeps the test's output open until it
// ends. It uses builtins only, so it starts no other process that could survive.
const hangScript = "while [ \"$SECONDS\" -lt 10 ]; do :; done\n"

// TestTimeoutUsageErrors checks that --timeout takes only a positive duration, needs a
// task, and is refused by the modes that run none.
func TestTimeoutUsageErrors(t *testing.T) {
	f := writeRunTasks(t)
	var cases []runCase
	for _, v := range []string{"", "0", "0s", "-5s", "30", "abc", "1d"} {
		cases = append(cases, runCase{name: "value " + v, args: []string{"-f", f, "--timeout", v, "hello"}, wantCode: 2,
			wantStderr: []string{`made: invalid --timeout "` + v + `": want a positive duration such as 30s, 5m or 1h30m` + "\n"}})
	}
	cases = append(cases,
		runCase{name: "no value", args: []string{"--timeout"}, wantCode: 2, wantStderr: []string{"made: flag --timeout needs an argument"}},
		runCase{name: "control characters", args: []string{"-f", f, "--timeout", "\x1b]0;x\a", "hello"}, wantCode: 2, wantStderr: []string{`made: invalid --timeout "\x1b]0;x\a"`}, notStderr: []string{"\x1b"}},
		runCase{name: "no task", args: []string{"-f", f, "--timeout", "5m"}, wantCode: 2, wantStderr: []string{"made: --timeout requires a task name\n"}, notStdout: []string{"Tasks in"}},
		runCase{name: "with -l", args: []string{"-f", f, "--timeout", "5m", "-l", "hello"}, wantCode: 2, wantStderr: []string{"made: --timeout cannot be used with -l\n"}, notStdout: []string{"Tasks in"}},
		runCase{name: "with --list", args: []string{"-f", f, "--list", "--timeout=5m"}, wantCode: 2, wantStderr: []string{"made: --timeout cannot be used with -l\n"}},
		runCase{name: "with -V", args: []string{"--timeout", "5m", "-V"}, wantCode: 2, wantStderr: []string{"made: --timeout cannot be used with -V\n"}, notStdout: []string{"made "}},
		runCase{name: "with --list-names", args: []string{"-f", f, "--timeout", "5m", "--list-names"}, wantCode: 2, wantStderr: []string{"made: --timeout cannot be used with --list-names\n"}},
		runCase{name: "with --json", args: []string{"-f", f, "--timeout", "5m", "--json", "hello"}, wantCode: 2, wantStderr: []string{"made: --json cannot be used when running a task"}},
		runCase{name: "with --check", args: []string{"-f", f, "--check", "--timeout", "5m"}, wantCode: 2, wantStderr: []string{"made: --check does not take --timeout\n"}},
		runCase{name: "with --skill", args: []string{"--skill", "--timeout", "5m"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with --timeout\n"}},
		runCase{name: "with init", args: []string{"--timeout", "5m", "init"}, wantCode: 2, wantStderr: []string{"made: init does not take --timeout\n"}},
		runCase{name: "with completion", args: []string{"--timeout", "5m", "completion", "bash"}, wantCode: 2, wantStderr: []string{"made: completion does not take --timeout\n"}},
		runCase{name: "with self-update", args: []string{"--timeout", "5m", "self-update"}, wantCode: 2, wantStderr: []string{"made: self-update does not take --timeout\n"}},
		runCase{name: "dry run, bad value", args: []string{"-f", f, "--dry-run", "--timeout", "0", "hello"}, wantCode: 2, wantStderr: []string{`made: invalid --timeout "0"`}, notStdout: []string{"argv:"}},
	)
	checkRunCases(t, cases)
}

// TestTimeoutRun checks the exit code and message of a task that times out, and that
// one finishing in time keeps its own status, 124 included. On Windows the hanging
// script may still run for a while after the test (see hangScript).
func TestTimeoutRun(t *testing.T) {
	requireCmd(t, "bash")
	f := writeTemp(t, "tasks.md", "### hang\n```bash\n"+hangScript+"```\n\n### ok\n```bash\n:\n```\n\n"+
		"### fail\n```bash\nexit 3\n```\n\n### own124\n```bash\nexit 124\n```\n\n### empty\n```bash\n```\n")
	quiet := []string{"made: "}
	checkRunCases(t, []runCase{
		{name: "times out", args: []string{"-f", f, "--timeout", "200ms", "hang"}, wantCode: 124, wantStderr: []string{"made: task \"hang\" timed out after 200ms\n"}, notStderr: []string{"context"}},
		{name: "succeeds in time", args: []string{"-f", f, "--timeout", "1m", "ok"}, notStderr: quiet},
		{name: "fails in time", args: []string{"-f", f, "--timeout=1m", "fail"}, wantCode: 3, notStderr: quiet},
		{name: "own 124", args: []string{"-f", f, "--timeout", "1m", "own124"}, wantCode: 124, notStderr: quiet},
		{name: "cannot start", args: []string{"-f", f, "--timeout", "1m", "empty"}, wantCode: 1, wantStderr: []string{"empty code block"}, notStderr: []string{"timed out"}},
		{name: "dry run", args: []string{"-f", f, "--dry-run", "--timeout", "1m", "hang"}, wantStdout: []string{"argv:"}, notStderr: quiet},
	})
}

// TestTimeoutStartupError checks that a task that cannot start reports why, however short
// the timeout, and that one that can start still times out.
func TestTimeoutStartupError(t *testing.T) {
	requireCmd(t, "bash")
	f := writeTemp(t, "tasks.md", "### hang\n```bash\n"+hangScript+"```\n")
	checkRunCases(t, []runCase{
		{name: "valid task", args: []string{"-f", f, "--timeout", "1ns", "hang"}, wantCode: 124, wantStderr: []string{"made: task \"hang\" timed out after 1ns\n"}},
	})
	t.Setenv("PATH", t.TempDir())
	checkRunCases(t, []runCase{
		{name: "missing interpreter", args: []string{"-f", f, "--timeout", "1ns", "hang"}, wantCode: 127, wantStderr: []string{`made: "bash" was not found on PATH`}, notStderr: []string{"timed out"}},
	})
}

// TestTimedOut checks which results of runner.Run count as a timeout once the timeout
// has cancelled the context: not the errors of a task that could not start. The context
// is cancelled before Run, so nothing here depends on timing.
func TestTimedOut(t *testing.T) {
	requireCmd(t, "bash")
	const after = time.Minute
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(taskTimedOut{after})
	check := func(t *testing.T, err error, want bool) {
		t.Helper()
		if d, ok := timedOut(ctx, err); d != after || ok != want {
			t.Errorf("timedOut(ctx, %v) = %v, %v; want %v, %v", err, d, ok, after, want)
		}
	}
	runTask := func(lang, script string) error {
		return runner.Run(ctx, nil, task.Task{Name: "t", Lang: lang, Script: script}, "", nil)
	}

	t.Run("valid task", func(t *testing.T) {
		err := runTask("bash", hangScript)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want context.Canceled", err)
		}
		check(t, err, true)
	})
	t.Run("exit 0", func(t *testing.T) { check(t, nil, true) })
	t.Run("arguments too large", func(t *testing.T) { check(t, &runner.ArgLimitError{Err: syscall.E2BIG}, false) })
	for _, tt := range []struct{ name, lang, script string }{
		{"unsupported language", "cobol", ":"},
		{"empty script", "bash", " \n"},
		{"NUL byte", "bash", "echo \x00"},
	} {
		t.Run(tt.name, func(t *testing.T) { check(t, runTask(tt.lang, tt.script), false) })
	}
	t.Run("interpreter not found", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		check(t, runTask("bash", ":"), false)
	})
	t.Run("interpreter not executable", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs Unix permission bits")
		}
		t.Setenv("PATH", filepath.Dir(writeTemp(t, "bash", "#!/bin/sh\n")))
		check(t, runTask("bash", ":"), false)
	})
}

// TestTimeoutWithEnvFile checks that --timeout and --env-file work together, in either
// order: the task gets the file's variables, whether it finishes in time or times out,
// and each flag still reports its own errors. The hang task exits 1 without them.
func TestTimeoutWithEnvFile(t *testing.T) {
	requireCmd(t, "bash")
	const check = "[ \"$MADE_TEST_BOTH\" = loaded ]\n"
	f := writeTemp(t, "tasks.md", "### ok\n```bash\n"+check+"```\n\n### hang\n```bash\n"+check+hangScript+"```\n")
	env := writeTemp(t, "ok.env", "MADE_TEST_BOTH=loaded\n")
	timedOut := []string{"made: task \"hang\" timed out after 500ms\n"}
	checkRunCases(t, []runCase{
		{name: "in time", args: []string{"-f", f, "--timeout", "1m", "--env-file", env, "ok"}, notStderr: []string{"made: "}},
		{name: "in time, other order", args: []string{"-f", f, "--env-file", env, "--timeout", "1m", "ok"}, notStderr: []string{"made: "}},
		{name: "times out", args: []string{"-f", f, "--timeout", "500ms", "--env-file", env, "hang"}, wantCode: 124, wantStderr: timedOut},
		{name: "times out, other order", args: []string{"-f", f, "--env-file", env, "--timeout", "500ms", "hang"}, wantCode: 124, wantStderr: timedOut},
		{name: "missing env file", args: []string{"-f", f, "--timeout", "1m", "--env-file", env + ".no", "ok"}, wantCode: 1, wantStderr: []string{"made: cannot read "}, notStderr: []string{"timed out"}},
		{name: "bad timeout", args: []string{"-f", f, "--env-file", env, "--timeout", "0", "ok"}, wantCode: 2, wantStderr: []string{`made: invalid --timeout "0"`}},
		{name: "dry run", args: []string{"-f", f, "--timeout", "1m", "--env-file", env, "--dry-run", "ok"}, wantStdout: []string{"env:\n  MADE_TEST_BOTH\nargv:\n"}},
	})
}

// TestWatchSignalsTimeout checks which of a signal and the timeout cancels the task,
// and that a signal after the timeout forces the teardown.
func TestWatchSignalsTimeout(t *testing.T) {
	const never = 50 * time.Millisecond
	fires := func(t *testing.T, name string, c <-chan struct{}) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s not closed", name)
		}
	}
	silent := func(t *testing.T, name string, c <-chan struct{}) {
		t.Helper()
		select {
		case <-c:
			t.Errorf("%s closed", name)
		case <-time.After(never):
		}
	}

	t.Run("timeout then signal", func(t *testing.T) {
		sigs := make(chan os.Signal, 2)
		ctx, force, stop, received := watchSignals(sigs, time.Millisecond)
		defer stop()
		fires(t, "ctx", ctx.Done())
		silent(t, "force", force)
		sigs <- os.Interrupt
		fires(t, "force", force)
		if d, ok := timedOut(ctx, nil); !ok || d != time.Millisecond {
			t.Errorf("timedOut = %v, %v; want 1ms, true", d, ok)
		}
		if sig := received(); sig != nil {
			t.Errorf("received() = %v, want nil: the timeout came first", sig)
		}
		// runner.Run takes a cause with a Signal method for a terminal signal.
		if _, ok := context.Cause(ctx).(interface{ Signal() os.Signal }); ok {
			t.Error("the timeout's cause reports a signal")
		}
	})

	t.Run("signal then timeout", func(t *testing.T) {
		sigs := make(chan os.Signal, 2)
		ctx, force, stop, received := watchSignals(sigs, 20*time.Millisecond)
		defer stop()
		sigs <- syscall.SIGTERM
		fires(t, "ctx", ctx.Done())
		silent(t, "force", force)
		if _, ok := timedOut(ctx, nil); ok || received() != syscall.SIGTERM {
			t.Errorf("timedOut = %v, received = %v; want the signal", ok, received())
		}
	})

	t.Run("both pending", func(t *testing.T) {
		for range 200 {
			sigs := make(chan os.Signal, 2)
			sigs <- syscall.SIGTERM
			ctx, force, stop, received := watchSignals(sigs, time.Nanosecond)
			fires(t, "ctx", ctx.Done())
			if received() != syscall.SIGTERM {
				t.Fatalf("received() = %v, want the pending signal to win", received())
			}
			select {
			case <-force:
				t.Fatal("the pending signal forced the teardown")
			default:
			}
			stop()
		}
	})

	t.Run("stopped first", func(t *testing.T) {
		ctx, _, stop, received := watchSignals(make(chan os.Signal), 20*time.Millisecond)
		stop()
		time.Sleep(never)
		if _, ok := timedOut(ctx, nil); ok || received() != nil {
			t.Errorf("timedOut = %v, received = %v after stop, want neither", ok, received())
		}
	})
}
