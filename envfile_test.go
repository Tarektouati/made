package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tarektouati/made/internal/testenv"
)

// envTasksMD is a task file whose check task passes only with the variables of envFileSrc
// loaded and the ones TestEnvFileRun sets kept.
const envTasksMD = "# T\n\n### check\n```bash\n" +
	"[ \"$MADE_TEST_NEW\" = s3cret ]\n" +
	"[ \"$MADE_TEST_SET\" = inherited ]\n" +
	"[ \"${MADE_TEST_EMPTY-unset}\" = '' ]\n" +
	"```\n"

const envFileSrc = "MADE_TEST_NEW=s3cret\nMADE_TEST_SET=s3cret\nMADE_TEST_EMPTY=s3cret\n"

// writeEnvFiles writes a task file and env files named by files, and returns the
// directory and the task file's path.
func writeEnvFiles(t *testing.T, files map[string]string) (dir, tasks string) {
	t.Helper()
	dir = t.TempDir()
	tasks = filepath.Join(dir, "tasks.md")
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(tasks, []byte(envTasksMD), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MADE_TEST_SET", "inherited")
	t.Setenv("MADE_TEST_EMPTY", "")
	return dir, tasks
}

func TestEnvFileRun(t *testing.T) {
	testenv.RequireCmd(t, "bash")
	dir, f := writeEnvFiles(t, map[string]string{"ok.env": envFileSrc, "bad.env": "A=1\ns3cret\n"})
	env, bad, missing := filepath.Join(dir, "ok.env"), filepath.Join(dir, "bad.env"), filepath.Join(dir, "no.env")
	quiet := []string{"s3cret"}
	checkRunCases(t, []runCase{
		{name: "loaded", args: []string{"-f", f, "--env-file", env, "check"}, notStderr: []string{"made:"}},
		{name: "single dash and =", args: []string{"-f", f, "-env-file=" + env, "check"}},
		{name: "never automatic", args: []string{"-f", f, "check"}, wantCode: 1},
		{name: "after the task it is an argument", args: []string{"-f", f, "check", "--env-file", env}, wantCode: 1, notStderr: []string{"made:"}},
		{name: "missing", args: []string{"-f", f, "--env-file", missing, "check"}, wantCode: 1, wantStderr: []string{"made: cannot read " + missing + ": "}},
		{name: "directory", args: []string{"-f", f, "--env-file", dir, "check"}, wantCode: 1, wantStderr: []string{"made: cannot read " + dir + ": is a directory\n"}},
		{name: "malformed", args: []string{"-f", f, "--env-file", bad, "check"}, wantCode: 1, wantStderr: []string{"made: cannot parse " + bad + `: line 2: missing "="` + "\n"}, notStderr: quiet},
		{name: "malformed, dry run", args: []string{"-f", f, "--dry-run", "--env-file", bad, "check"}, wantCode: 1, wantStderr: []string{"line 2"}, notStdout: []string{"argv:", "s3cret"}, notStderr: quiet},
		{name: "unknown task first", args: []string{"-f", f, "--env-file", missing, "nope"}, wantCode: 1, wantStderr: []string{`unknown task "nope"`}, notStderr: []string{"cannot read"}},
	})
	if v, ok := os.LookupEnv("MADE_TEST_NEW"); ok {
		t.Errorf("made's own environment was changed: MADE_TEST_NEW=%q", v)
	}
}

// TestEnvFileUsage checks the usage errors, and that a mode that runs no task ignores
// the flag, like --no-chdir, without reading the file.
func TestEnvFileUsage(t *testing.T) {
	_, f := writeEnvFiles(t, nil)
	refused := func(cmd string) []string { return []string{"made: " + cmd + " does not take --env-file\n"} }
	checkRunCases(t, []runCase{
		{name: "empty path", args: []string{"-f", f, "--env-file", "", "check"}, wantCode: 2, wantStderr: []string{"made: --env-file requires a file path\n"}},
		{name: "no value", args: []string{"--env-file"}, wantCode: 2, wantStderr: []string{"made: flag --env-file needs an argument"}},
		{name: "twice", args: []string{"-f", f, "--env-file", "a", "--env-file", "b", "check"}, wantCode: 2, wantStderr: []string{"made: --env-file can be given only once\n"}},
		{name: "list", args: []string{"-f", f, "--env-file", "missing", "-l"}, wantStdout: []string{"check"}, notStderr: []string{"missing"}},
		{name: "no task", args: []string{"-f", f, "--env-file", "missing"}, wantStdout: []string{"check"}},
		{name: "version", args: []string{"--env-file", "missing", "-V"}, wantStdout: []string{"made "}},
		{name: "--check", args: []string{"-f", f, "--env-file", "missing", "--check"}},
		{name: "init", args: []string{"--env-file", "a", "init"}, wantCode: 2, wantStderr: refused("init")},
		{name: "completion", args: []string{"--env-file", "a", "completion", "bash"}, wantCode: 2, wantStderr: refused("completion")},
		{name: "self-update", args: []string{"--env-file", "a", "self-update"}, wantCode: 2, wantStderr: refused("self-update")},
		{name: "--skill", args: []string{"--env-file", "a", "--skill"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with --env-file\n"}},
	})
}

// TestEnvFileDryRun checks that --dry-run names the file and its variables, marks those
// already set, and never prints a value.
func TestEnvFileDryRun(t *testing.T) {
	testenv.RequireCmd(t, "bash")
	dir, f := writeEnvFiles(t, map[string]string{".env": envFileSrc})
	t.Chdir(dir)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-f", f, "--env-file", ".env", "--dry-run", "check"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run = %d, want 0\nstderr: %s", code, &stderr)
	}
	want := "\nenv-file:    " + filepath.Join(wd, ".env") + "\n" +
		"env:\n" +
		"  MADE_TEST_NEW\n" +
		"  MADE_TEST_SET (already set, not loaded)\n" +
		"  MADE_TEST_EMPTY (already set, not loaded)\n" +
		"argv:\n"
	// The script itself names s3cret, so only look before it.
	head, _, _ := bytes.Cut(stdout.Bytes(), []byte("script:\n"))
	checkContains(t, "stdout", string(head), []string{want}, true)
	checkContains(t, "stdout", string(head), []string{"s3cret", "inherited"}, false)
	checkContains(t, "stderr", stderr.String(), []string{"s3cret"}, false)
}

// TestEnvFileDryRunNoVariables checks that --dry-run says so when the env file has no
// variables, rather than printing a header with nothing under it.
func TestEnvFileDryRunNoVariables(t *testing.T) {
	testenv.RequireCmd(t, "bash")
	dir, f := writeEnvFiles(t, map[string]string{".env": "# only a comment\n\n  \t\n"})
	env := filepath.Join(dir, ".env")
	checkRunCases(t, []runCase{{
		name:       "no variables",
		args:       []string{"-f", f, "--env-file", env, "--dry-run", "check"},
		wantStdout: []string{"\nenv-file:    " + env + "\nenv:         (none)\nargv:\n"},
	}})
}
