//go:build unix

package e2e

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// recordingInterpreter is a fake interpreter that writes its working directory and
// then each of its arguments ($0 first), NUL-separated, to $MADE_TEST_RECORD.
const recordingInterpreter = "#!/bin/sh\n" +
	"{ pwd -P; printf '\\0%s' \"$0\"; for a in \"$@\"; do printf '\\0%s' \"$a\"; done; } >\"$MADE_TEST_RECORD\"\n"

// dryRun is what made --dry-run printed, read back.
type dryRun struct {
	dir, interp string
	argv        []string // with <script> replaced by the script
}

// parseDryRun reads made --dry-run's printout. Arguments are plain apart from the
// empty one, which is printed as "".
func parseDryRun(t *testing.T, out string) dryRun {
	t.Helper()
	head, script, ok := strings.Cut(out, "\nscript:\n")
	if !ok {
		t.Fatalf("no script: section in\n%s", out)
	}
	var d dryRun
	inArgv := false
	for line := range strings.Lines(head + "\n") {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case inArgv && strings.HasPrefix(line, "  "):
			a := strings.TrimPrefix(line, "  ")
			switch a {
			case `""`:
				a = ""
			case "<script>":
				a = script
			}
			d.argv = append(d.argv, a)
		case strings.HasPrefix(line, "dir:"):
			d.dir = strings.TrimSpace(strings.TrimPrefix(line, "dir:"))
		case strings.HasPrefix(line, "interpreter:"):
			d.interp = strings.TrimSpace(strings.TrimPrefix(line, "interpreter:"))
		case line == "argv:":
			inArgv = true
		}
	}
	return d
}

// TestDryRunMatchesRun checks, through the real binary, that what made --dry-run
// prints is what made then runs: the same interpreter, argv and directory. The
// Madefile is found in a parent directory, so discovery, the trust check and the
// change to the Madefile's directory all take part.
func TestDryRunMatchesRun(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "Madefile.md"),
		"# T\n\n### sh\n```bash\necho \"$1\"\n\tcd sub && ls\n```\n\n"+
			"### py\n```python\n-1\n```\n\n"+
			"### fish\n```fish\necho $argv\n```\n")
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range []string{"bash", "python3", "fish"} {
		writeFile(t, filepath.Join(bin, name), recordingInterpreter)
		if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rec := filepath.Join(t.TempDir(), "record")
	env := []string{"PATH=" + bin, "MADE_TEST_RECORD=" + rec}
	args := []string{"--", "a b", "", "-x", "--"}

	for _, task := range []string{"sh", "py", "fish"} {
		t.Run(task, func(t *testing.T) {
			_ = os.Remove(rec)
			stdout, stderr, code := runMadeEnv(t, nested, env, append([]string{"--dry-run", task}, args...)...)
			if code != 0 {
				t.Fatalf("made --dry-run %s: exit %d\nstderr: %s", task, code, stderr)
			}
			if _, err := os.Stat(rec); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("made --dry-run started the interpreter (record: %v)", err)
			}
			d := parseDryRun(t, stdout)

			if _, stderr, code = runMadeEnv(t, nested, env, append([]string{task}, args...)...); code != 0 {
				t.Fatalf("made %s: exit %d\nstderr: %s", task, code, stderr)
			}
			b, err := os.ReadFile(rec)
			if err != nil {
				t.Fatalf("read record: %v", err)
			}
			parts := strings.Split(string(b), "\x00")
			gotDir, gotArgv := strings.TrimSuffix(parts[0], "\n"), parts[1:]

			if d.dir != root || gotDir != root {
				t.Errorf("dir: printed %q, ran in %q; want %q", d.dir, gotDir, root)
			}
			if len(gotArgv) == 0 || d.interp != gotArgv[0] {
				t.Errorf("interpreter: printed %q, ran %q", d.interp, gotArgv)
			}
			// The printout ends the script with a newline when it lacks one.
			equal := slices.EqualFunc(d.argv, gotArgv, func(printed, ran string) bool {
				return printed == ran || printed == ran+"\n"
			})
			if !equal {
				t.Errorf("argv: printed %q\nran            %q", d.argv, gotArgv)
			}
		})
	}
}

// TestDryRunShowsCodeHiddenByLoneCR checks that code after a lone CR in a comment,
// which python and node run, is printed on a line of its own, not as part of the
// comment. A file with LF line endings keeps a lone CR in the script.
func TestDryRunShowsCodeHiddenByLoneCR(t *testing.T) {
	for _, tc := range []struct{ interp, fence, comment, code string }{
		{"python3", "python", "# cleanup", `print("HIDDEN")`},
		{"node", "node", "// cleanup", `console.log("HIDDEN")`},
	} {
		t.Run(tc.fence, func(t *testing.T) {
			requireCmd(t, tc.interp)
			dir := writeTasks(t, "Madefile.md", "### t\n```"+tc.fence+"\n"+tc.comment+"\r"+tc.code+"\n```\n")
			stdout, stderr, code := runMade(t, dir, "t")
			if code != 0 || stdout != "HIDDEN\n" {
				t.Fatalf("made t: exit %d, stdout %q (stderr: %s); want the hidden line run", code, stdout, stderr)
			}
			stdout, stderr, code = runMade(t, dir, "--dry-run", "t")
			if code != 0 {
				t.Fatalf("made --dry-run t: exit %d (stderr: %s)", code, stderr)
			}
			if want := "\nscript:\n" + tc.comment + `\r` + "\n" + tc.code + "\n"; !strings.HasSuffix(stdout, want) {
				t.Errorf("made --dry-run t: stdout =\n%s\nwant it to end with%s", stdout, want)
			}
		})
	}
}
