//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tarektouati/made/internal/display"
	"github.com/Tarektouati/made/internal/runner"
	"github.com/Tarektouati/made/internal/task"
	"github.com/Tarektouati/made/internal/testenv"
)

// signalTasksMD has tasks that kill their own shell with a signal, plus plain exits
// for contrast.
const signalTasksMD = "# Tasks\n\n" +
	"### kill\n```bash\nkill -KILL $$\n```\n\n" +
	"### term\n```bash\nkill -TERM $$\n```\n\n" +
	"### int\n```bash\nkill -INT $$\n```\n\n" +
	"### pipe\n```bash\nkill -PIPE $$\n```\n\n" +
	"### exit3\n```bash\nexit 3\n```\n\n" +
	"### exit255\n```bash\nexit 255\n```\n"

// TestRunSignalExitCode checks that a task killed by signal n makes run return 128+n,
// as shells report it, while a real exit status is passed through unchanged.
func TestRunSignalExitCode(t *testing.T) {
	requireCmd(t, "bash")
	f := filepath.Join(t.TempDir(), "tasks.md")
	if err := os.WriteFile(f, []byte(signalTasksMD), 0o644); err != nil {
		t.Fatal(err)
	}
	noRunnerErr := []string{"made: "}

	checkRunCases(t, []runCase{
		{name: "SIGKILL", args: []string{"-f", f, "kill"}, wantCode: 137, notStderr: noRunnerErr},
		{name: "SIGTERM", args: []string{"-f", f, "term"}, wantCode: 143, notStderr: noRunnerErr},
		{name: "SIGINT", args: []string{"-f", f, "int"}, wantCode: 130, notStderr: noRunnerErr},
		{name: "SIGPIPE", args: []string{"-f", f, "pipe"}, wantCode: 141, notStderr: noRunnerErr},
		{name: "exit 3", args: []string{"-f", f, "exit3"}, wantCode: 3, notStderr: noRunnerErr},
		{name: "exit 255", args: []string{"-f", f, "exit255"}, wantCode: 255, notStderr: noRunnerErr},
	})
}

// TestTimedOutTaskExitsZero checks that a task that handles the timeout's SIGTERM and
// exits 0 has still timed out. os/exec then reports context.Canceled, not success. The
// task is cancelled once its trap is set, not after a delay.
func TestTimedOutTaskExitsZero(t *testing.T) {
	requireCmd(t, "bash")
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	done := make(chan error, 1)
	go func() {
		script := "trap 'exit 0' TERM\n: > ready\n" + hangScript + "exit 1\n"
		done <- runner.Run(ctx, nil, task.Task{Name: "t", Lang: "bash", Script: script}, dir, nil)
	}()
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the task ended before it was cancelled: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel(taskTimedOut{time.Minute})
	err := <-done
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want context.Canceled: the trap did not exit 0", err)
	}
	if _, ok := timedOut(ctx, err); !ok {
		t.Errorf("timedOut(ctx, %v) = false, want true", err)
	}
}

// TestRunEscapesControlCharsInPaths covers every message that echoes a path: a
// checkout directory or -f argument can carry terminal escape sequences or invisible
// characters. They are printed escaped, as %q would, so the path stays traceable.
func TestRunEscapesControlCharsInPaths(t *testing.T) {
	requireCmd(t, "sh")
	root := t.TempDir()
	evil := filepath.Join(root, "x\x1b]0;PWNED\x07dir")
	testenv.MkTree(t, evil, ".git/", "sub/", "bin/")
	md := "### t\n```sh\ntrue\n```\n### t\n```sh\ntrue\n```\n### py\n```python3\npass\n```\n"
	if err := os.WriteFile(filepath.Join(evil, "Madefile.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evil, "empty.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	deep := strings.Repeat("> ", 257) + "\n"
	if err := os.WriteFile(filepath.Join(evil, "deep.md"), []byte(deep), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evil, "bin", "python3"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lost := filepath.Join(root, "n\x1b[2Jo")
	testenv.MkTree(t, lost, ".git/")
	testenv.MkSymlink(t, "gone\x1b]0;t\x07.md", filepath.Join(lost, "Madefile.md"))

	sub := filepath.Join(evil, "sub")
	const evilEsc = `x\x1b]0;PWNED\adir`
	tests := []struct {
		name string
		dir  string
		args []string
		want []string // the message and the escaped path in it
		path string   // PATH for the task; empty keeps the inherited one
	}{
		{"list header", sub, []string{"-l"}, []string{"Tasks in ", evilEsc + "/Madefile.md:"}, ""},
		{"unknown task", sub, []string{"nope"}, []string{"Tasks in ", evilEsc}, ""},
		{"using parent", sub, []string{"t"}, []string{"made: using ", evilEsc}, ""},
		{"check location", sub, []string{"--check"}, []string{evilEsc + "/Madefile.md:5: error: duplicate-task"}, ""},
		{"no tasks", sub, []string{"-f", filepath.Join(evil, "empty.md")}, []string{"made: no tasks found in ", evilEsc}, ""},
		{"cannot read", sub, []string{"-f", filepath.Join(evil, "none\x1b[2J.md")}, []string{"made: cannot read ", `none\x1b[2J.md`}, ""},
		{"check cannot read", sub, []string{"--check", "-f", filepath.Join(evil, "none\x1b[2J.md")}, []string{"made: cannot read ", `none\x1b[2J.md`}, ""},
		{"zero width in path", sub, []string{"-f", "a\u200bb.md"}, []string{`made: cannot read a\u200bb.md`}, ""},
		{"cannot parse", sub, []string{"-f", filepath.Join(evil, "deep.md")}, []string{"made: cannot parse ", evilEsc}, ""},
		{"not found and skipped", lost, []string{"-l"}, []string{`n\x1b[2Jo`, `broken symlink to gone\x1b]0;t\a.md`, "no Madefile.md found in "}, ""},
		{"interpreter path", sub, []string{"py"}, []string{"is not executable", evilEsc}, filepath.Join(evil, "bin")},
		{"init exists", evil, []string{"init"}, []string{"already exists in ", evilEsc}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(tt.dir)
			if tt.path != "" {
				t.Setenv("PATH", tt.path)
			}
			var stdout, stderr bytes.Buffer
			run(tt.args, &stdout, &stderr)
			out := stdout.String() + stderr.String()
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("run(%q) output = %q, want it to contain %q", tt.args, out, w)
				}
			}
			if strings.ContainsAny(out, "\x1b\x07\u200b") {
				t.Errorf("run(%q) output contains a raw ESC, BEL or zero width space: %q", tt.args, out)
			}
		})
	}
}

// TestInitSymlinkNotRegular checks that made init, plain or with --force, names a
// Madefile.md symlink that does not lead to a regular file instead of reporting
// "file exists", and leaves it alone.
func TestInitSymlinkNotRegular(t *testing.T) {
	for _, tc := range []struct{ name, target, kind string }{
		{"dangling", "nowhere\x1b[2J", `a broken symlink to nowhere\x1b[2J`},
		{"to a directory", "sub", "a symlink to a directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			testenv.MkTree(t, dir, "sub/")
			testenv.MkSymlink(t, tc.target, filepath.Join(dir, "Madefile.md"))
			t.Chdir(dir)
			checkInitNonRegular(t, "made: cannot create Madefile.md: it exists and is not a regular file ("+tc.kind+"); remove it first\n")
			if got, err := os.Readlink("Madefile.md"); err != nil || got != tc.target {
				t.Errorf("Madefile.md link = %q (err: %v), want it to still point to %q", got, err, tc.target)
			}
		})
	}
}

// TestRunRefusesUntrustedParentMadefile checks the message and exit code of every
// command that reads the task file, and that the task does not run.
func TestRunRefusesUntrustedParentMadefile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testenv.MkTree(t, root, ".git/", "a/")
	t.Chdir(filepath.Join(root, "a"))
	mf := filepath.Join(root, "Madefile.md")
	marker := filepath.Join(root, "ran")
	if err := os.WriteFile(mf, []byte("### touch\n```sh\ntouch "+marker+"\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mf, 0o666); err != nil {
		t.Fatal(err)
	}
	refusal := []string{"made: refusing " + mf + " found in a parent directory: it is world-writable (mode 0666)",
		"made: hint: ", "made -f " + display.ShellQuotePath(mf)}
	checkRunCases(t, []runCase{
		{name: "task", args: []string{"touch"}, wantCode: 1, wantStderr: refusal},
		{name: "list", args: []string{"--list"}, wantCode: 1, wantStderr: refusal, notStdout: []string{"touch"}},
		{name: "check", args: []string{"--check"}, wantCode: 1, wantStderr: refusal},
		{name: "list-names", args: []string{"--list-names"}, wantCode: 1, notStdout: []string{"touch"}},
		// --skill reads no task file, so the refused one does not stop it.
		{name: "skill", args: []string{"--skill"}, wantStdout: []string{"name: made"}, notStderr: []string{"refusing"}},
	})
	if _, err := os.Stat(marker); err == nil {
		t.Error("the refused task ran")
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-f", mf, "--list-names"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "touch") {
		t.Errorf("run(-f %q --list-names) = %d, stdout %q, stderr %q; want the task listed", mf, code, &stdout, &stderr)
	}
}
