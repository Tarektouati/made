//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// fakeInterpreter puts an executable named name, which only fails, alone on PATH and
// returns its path.
func fakeInterpreter(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return p
}

// TestDryRunOutput checks the whole printout: file and line, task, directory,
// interpreter, argv one element per line with the script as <script>, then the script
// with control and invisible characters escaped and newlines and tabs kept.
func TestDryRunOutput(t *testing.T) {
	bash := fakeInterpreter(t, "bash")
	dir := t.TempDir()
	f := filepath.Join(dir, "tasks.md")
	src := "# T\n\n### deploy\nDeploys.\n```bash\necho \"$1\"\n\tprintf '\x1b[2J'\u202e\n```\n"
	if err := os.WriteFile(f, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-f", f, "--dry-run", "deploy", "--", "prod", "a b", "", "\x1b]0;x\a"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run = %d, want 0\nstderr: %s", code, &stderr)
	}
	want := "file:        " + f + ":3\n" +
		"task:        deploy\n" +
		"dir:         " + dir + "\n" +
		"interpreter: " + bash + "\n" +
		"argv:\n" +
		"  " + bash + "\n  -e\n  -o\n  pipefail\n  -c\n  <script>\n  made\n  prod\n  a b\n  \"\"\n  \\x1b]0;x\\a\n" +
		"script:\n" +
		"echo \"$1\"\n\tprintf '\\x1b[2J'\\u202e\n"
	if got := stdout.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
}

// TestDryRunNoChdir checks that a task that would run in the current directory shows
// it, and that a script starting with "-" is shown with the space made adds.
func TestDryRunNoChdir(t *testing.T) {
	fakeInterpreter(t, "bash")
	f := filepath.Join(t.TempDir(), "tasks.md")
	if err := os.WriteFile(f, []byte("### t\n```bash\n-x\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	t.Chdir(wd)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	checkRunCases(t, []runCase{{
		name:       "no-chdir",
		args:       []string{"-f", f, "--no-chdir", "--dry-run", "t"},
		wantStdout: []string{"dir:         " + cwd + "\n", "script:\n -x\n"},
	}})
}

// TestDryRunFailsLikeRun checks that a task that could not start fails the dry run
// with the run's message and exit code, and prints nothing on stdout.
func TestDryRunFailsLikeRun(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	f := filepath.Join(t.TempDir(), "tasks.md")
	src := "### t\n```bash\necho\n```\n\n### e\n```bash\n\n```\n\n### u\n```cobol\nx\n```\n"
	if err := os.WriteFile(f, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	notOut := []string{"file:", "argv:"}
	checkRunCases(t, []runCase{
		{name: "missing interpreter", args: []string{"-f", f, "--dry-run", "t"}, wantCode: 127, wantStderr: []string{`made: "bash" was not found on PATH`}, notStdout: notOut},
		{name: "empty", args: []string{"-f", f, "--dry-run", "e"}, wantCode: 1, wantStderr: []string{`task "e" has an empty code block`}, notStdout: notOut},
		{name: "unsupported", args: []string{"-f", f, "--dry-run", "u"}, wantCode: 1, wantStderr: []string{`unsupported language "cobol"`}, notStdout: notOut},
	})
}
