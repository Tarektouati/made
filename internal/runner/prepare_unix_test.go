//go:build !windows

package runner

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tarektouati/made/internal/task"
)

// recorder is a fake interpreter that writes its working directory and then each of its
// arguments ($0 first), NUL-terminated, to the file named by $MADE_TEST_RECORD.
const recorder = "#!/bin/sh\n" +
	"{ pwd -P; printf '\\0%s' \"$0\"; for a in \"$@\"; do printf '\\0%s' \"$a\"; done; } >\"$MADE_TEST_RECORD\"\n"

// readRecord returns the directory and argv a recorder wrote.
func readRecord(t *testing.T, path string) (dir string, argv []string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	parts := strings.Split(string(b), "\x00")
	return strings.TrimSuffix(parts[0], "\n"), parts[1:]
}

func TestPrepareArgv(t *testing.T) {
	bins := []fakeBin{}
	for _, n := range []string{"bash", "sh", "zsh", "fish", "python3", "node", "ruby", "perl"} {
		bins = append(bins, fakeBin{n, 0o755, "#!/bin/sh\n"})
	}
	dir := fakePath(t, bins...)
	p := func(n string) string { return filepath.Join(dir, n) }
	args := []string{"a", "-x"}
	tests := []struct {
		lang, script string
		want         []string
	}{
		{"", "echo", []string{p("bash"), "-e", "-o", "pipefail", "-c", "echo", "made", "a", "-x"}},
		{"Bash", "-v", []string{p("bash"), "-e", "-o", "pipefail", "-c", " -v", "made", "a", "-x"}},
		{"sh", "echo", []string{p("sh"), "-e", "-c", "echo", "made", "a", "-x"}},
		{"zsh", "echo", []string{p("zsh"), "-e", "-o", "pipefail", "-c", "echo", "made", "a", "-x"}},
		{"fish", "echo", []string{p("fish"), "-c", "echo", "--", "a", "-x"}},
		{"python", "-1", []string{p("python3"), "-c", "-1", "a", "-x"}},
		{"js", "1", []string{p("node"), "-e", "1", "--", "a", "-x"}},
		{"ruby", "1", []string{p("ruby"), "-e", "1", "--", "a", "-x"}},
		{"perl", "1", []string{p("perl"), "-e", "1", "--", "a", "-x"}},
	}
	for _, tt := range tests {
		t.Run(tt.lang+"/"+tt.script, func(t *testing.T) {
			c, err := Prepare(task.Task{Name: "t", Lang: tt.lang, Script: tt.script}, "/work", args)
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			if !slices.Equal(c.Args, tt.want) {
				t.Errorf("Args = %q, want %q", c.Args, tt.want)
			}
			if c.Path != tt.want[0] || c.Dir != "/work" {
				t.Errorf("Path, Dir = %q, %q; want %q, /work", c.Path, c.Dir, tt.want[0])
			}
			if s := c.Args[c.ScriptIndex]; strings.TrimPrefix(s, " ") != tt.script {
				t.Errorf("Args[ScriptIndex] = %q, want the script %q", s, tt.script)
			}
		})
	}
}

func TestPreparePythonFallback(t *testing.T) {
	dir := fakePath(t, fakeBin{"python", 0o755, "#!/bin/sh\n"})
	c, err := Prepare(task.Task{Name: "t", Lang: "python", Script: "pass"}, "", nil)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if c.Name != "python" || c.Path != filepath.Join(dir, "python") {
		t.Errorf("Name, Path = %q, %q; want the python fallback", c.Name, c.Path)
	}
}

func TestPrepareNotExecutable(t *testing.T) {
	fakePath(t, fakeBin{"bash", 0o644, "#!/bin/sh\n"})
	_, err := Prepare(task.Task{Name: "t", Script: "echo"}, "", nil)
	var ie *InterpreterError
	if !errors.As(err, &ie) || !errors.Is(err, fs.ErrPermission) || ie.ExitCode() != 126 {
		t.Fatalf("Prepare = %v, want a not-executable *InterpreterError (126)", err)
	}
}

// TestPrepareMatchesRun is the drift test: the process Run starts gets exactly the
// argv and working directory Prepare reports.
func TestPrepareMatchesRun(t *testing.T) {
	for _, lang := range []string{"bash", "python", "fish"} {
		t.Run(lang, func(t *testing.T) {
			bin := map[string]string{"bash": "bash", "python": "python3", "fish": "fish"}[lang]
			fakePath(t, fakeBin{bin, 0o755, recorder})
			rec := filepath.Join(t.TempDir(), "record")
			t.Setenv("MADE_TEST_RECORD", rec)
			work := t.TempDir()
			tk := task.Task{Name: "t", Lang: lang, Script: "-echo 'x'\n\tline 2\n"}
			args := []string{"a", "b c", "-x", "", "--"}

			c, err := Prepare(tk, work, args)
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			if _, statErr := os.Stat(rec); !errors.Is(statErr, fs.ErrNotExist) {
				t.Fatalf("Prepare started the interpreter (record: %v)", statErr)
			}
			if runErr := Run(t.Context(), nil, tk, work, args); runErr != nil {
				t.Fatalf("Run: %v", runErr)
			}
			gotDir, gotArgv := readRecord(t, rec)
			wantDir, err := filepath.EvalSymlinks(c.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if gotDir != wantDir {
				t.Errorf("Run's directory %q, Prepare's %q", gotDir, wantDir)
			}
			if !slices.Equal(gotArgv, c.Args) {
				t.Errorf("Run's argv %q\nPrepare's    %q", gotArgv, c.Args)
			}
		})
	}
}
