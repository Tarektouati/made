package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const envTaskMD = "### show\n```bash\necho \"$MADE_TEST_A|$MADE_TEST_B\"\n```\n"

// TestEnvFile checks that --env-file is relative to the current directory, not the task
// file's, that a variable already set wins, and that a .env is never read by itself.
func TestEnvFile(t *testing.T) {
	requireBash(t)
	dir := writeTasks(t, "Madefile.md", envTaskMD)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".env"), "MADE_TEST_A=root\nMADE_TEST_B=root\n")
	writeFile(t, filepath.Join(sub, ".env"), "export MADE_TEST_A='sub $x'\nMADE_TEST_B=sub # c\n")
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"current directory", nil, []string{"--env-file", ".env", "show"}, "sub $x|sub"},
		{"parent", nil, []string{"--env-file=../.env", "show"}, "root|root"},
		{"set wins", []string{"MADE_TEST_A=", "MADE_TEST_B=shell"}, []string{"--env-file", ".env", "show"}, "|shell"},
		{"not automatic", nil, []string{"show"}, "|"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// -f, so the check on a parent directory's Madefile does not matter.
			stdout, stderr, code := runMadeEnv(t, sub, tc.env, append([]string{"-f", "../Madefile.md"}, tc.args...)...)
			if code != 0 || strings.TrimSpace(stdout) != tc.want {
				t.Errorf("made %q: exit %d, stdout %q; want 0, %q\nstderr: %s", tc.args, code, stdout, tc.want, stderr)
			}
		})
	}
}

// TestEnvFileFromPipe checks that the env file can be a pipe, as from a secret manager.
func TestEnvFileFromPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/stdin needs Unix")
	}
	requireBash(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, madeBin, "--env-file", "/dev/stdin", "show")
	cmd.Dir = writeTasks(t, "Madefile.md", envTaskMD)
	cmd.Stdin = strings.NewReader("MADE_TEST_A=1\nMADE_TEST_B=2\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil || stdout.String() != "1|2\n" {
		t.Errorf("made --env-file /dev/stdin: %v, stdout %q; want 1|2\nstderr: %s", err, &stdout, &stderr)
	}
}
