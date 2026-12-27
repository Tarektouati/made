package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Tarektouati/made/internal/parser"
	"github.com/Tarektouati/made/internal/testenv"
)

// madeBin is the path to the compiled binary under test, set by TestMain.
var madeBin string

// Markdown fixtures. These use double-quoted strings (not raw strings) because the
// fenced code blocks contain backticks, which would terminate a Go raw string.
const madefileMD = "# made test fixture\n\n" +
	"## Tasks\n\n" +
	"### say-hello\n" +
	"Prints a friendly greeting.\n" +
	"```bash\n" +
	"echo hello\n" +
	"```\n\n" +
	"### build\n" +
	"Compiles all packages.\n" +
	"```bash\n" +
	"echo building\n" +
	"```\n"

const tasksMD = "### greet\n" +
	"```bash\n" +
	"echo hi-from-tasks\n" +
	"```\n"

// proseMD has no H3 + code block, so parser.Parse yields zero tasks.
const proseMD = "# made\n\nJust prose. No tasks defined here.\n"

func TestMain(m *testing.M) {
	setTestUmask()
	// The PTY tests run made on a real terminal, where it would check github.com for
	// a new release and write to the user's cache directory.
	if err := os.Setenv("MADE_NO_UPDATE_CHECK", "1"); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: setenv:", err)
		os.Exit(1)
	}
	dir, err := os.MkdirTemp("", "made-e2e")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: mktemp:", err)
		os.Exit(1)
	}
	bin := filepath.Join(dir, "made")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "github.com/Tarektouati/made")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: build made:", err)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}
	madeBin = bin

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// runMade execs the binary in dir and returns its stdout, stderr, and exit code
// (0 on success, the process exit code otherwise).
func runMade(t *testing.T, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runMadeEnv(t, dir, nil, args...)
}

// runMadeEnv is runMade with extra KEY=VALUE environment entries, which override the
// inherited environment.
func runMadeEnv(t *testing.T, dir string, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), madeBin, args...)
	cmd.Dir = dir
	if env != nil {
		// Later entries win: os/exec dedups the environment, keeping the last value per key.
		cmd.Env = append(os.Environ(), env...)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("running made %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

// writeTasks creates a TempDir containing name with the given content.
func writeTasks(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return dir
}

// requireCmd skips the test when name is not on PATH (see testenv.RequireCmd).
func requireCmd(t *testing.T, name string) {
	t.Helper()
	testenv.RequireCmd(t, name)
}

// requireBash skips the test when bash is not on PATH (Git Bash provides it on
// windows-latest CI).
func requireBash(t *testing.T) {
	t.Helper()
	requireCmd(t, "bash")
}

func TestRunTask(t *testing.T) {
	requireBash(t)
	dir := writeTasks(t, "Madefile.md", madefileMD)
	stdout, stderr, code := runMade(t, dir, "say-hello")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "hello\n" {
		t.Errorf("stdout = %q, want %q", stdout, "hello\n")
	}
}

func TestRunCRLFTask(t *testing.T) {
	requireBash(t)
	dir := writeTasks(t, "crlf.md", "### crlf\r\n```bash\r\nif true; then\r\n  echo yes\r\nfi\r\n```\r\n")
	stdout, stderr, code := runMade(t, dir, "-f", "crlf.md", "crlf")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "yes\n" {
		t.Errorf("stdout = %q, want %q", stdout, "yes\n")
	}
}

func TestRunTaskCustomFile(t *testing.T) {
	requireBash(t)
	dir := writeTasks(t, "tasks.md", tasksMD)
	stdout, stderr, code := runMade(t, dir, "-f", "tasks.md", "greet")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "hi-from-tasks\n" {
		t.Errorf("stdout = %q, want %q", stdout, "hi-from-tasks\n")
	}
}

func TestRunTaskWithBOM(t *testing.T) {
	requireBash(t)
	dir := writeTasks(t, "bom.md", "\xef\xbb\xbf### bom\n```\necho bom\n```\n")
	stdout, stderr, code := runMade(t, dir, "-f", "bom.md", "bom")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "bom\n" {
		t.Errorf("stdout = %q, want %q", stdout, "bom\n")
	}
}

func TestListNoArgs(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", madefileMD)
	stdout, stderr, code := runMade(t, dir)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	for _, want := range []string{
		"say-hello", "Prints a friendly greeting.",
		"build", "Compiles all packages.",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("list output missing %q; got:\n%s", want, stdout)
		}
	}
}

func TestInlineMarkupTaskNames(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", "### Build `all` now\n"+
		"Run the *fast* build.\n\n"+
		"```bash\necho built-all\n```\n\n"+
		"### `onlycode`\n"+
		"```bash\necho only-code\n```\n")

	stdout, stderr, code := runMade(t, dir, "-l")
	if code != 0 {
		t.Fatalf("list exit = %d (stderr: %s)", code, stderr)
	}
	for _, want := range []string{"Build all now  Run the fast build.", "  onlycode"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("list output missing %q; got:\n%s", want, stdout)
		}
	}

	requireBash(t)
	for name, want := range map[string]string{"Build all now": "built-all\n", "onlycode": "only-code\n"} {
		stdout, stderr, code := runMade(t, dir, name)
		if code != 0 || stdout != want {
			t.Errorf("made %q = %q, exit %d (stderr: %s), want %q", name, stdout, code, stderr, want)
		}
	}
	if _, _, code := runMade(t, dir, ""); code == 0 {
		t.Errorf("made \"\" exit = 0, want non-zero: no task has an empty name")
	}
}

// TestRepoMadefileList checks the repo's own Madefile.md lists the bench task with
// its inline code spans intact, as shown in the README example output.
func TestRepoMadefileList(t *testing.T) {
	stdout, stderr, code := runMade(t, "..", "-l")
	if code != 0 {
		t.Fatalf("list exit = %d (stderr: %s)", code, stderr)
	}
	const want = "  bench      Benchmarks the working tree against a base ref (default origin/main): " +
		"Go benchmarks (benchstat), CLI timings (hyperfine) and binary size. " +
		"Needs hyperfine and benchstat on PATH. Usage: made bench [base-ref] [out-dir].\n"
	if !strings.Contains(stdout, want) {
		t.Errorf("list output missing %q; got:\n%s", want, stdout)
	}
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	// Git may check README.md out with CRLF line endings (Windows runners).
	if !strings.Contains(strings.ReplaceAll(string(readme), "\r\n", "\n"), stdout) {
		t.Errorf("README example output is stale; made -l prints:\n%s", stdout)
	}
}

// TestRepoMadefileCITasks pins the bodies of the repo Madefile tasks that CI runs, so
// an edit such as appending `|| true` cannot quietly weaken CI.
func TestRepoMadefileCITasks(t *testing.T) {
	src, err := os.ReadFile("../Madefile.md")
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := parser.Parse([]byte(strings.ReplaceAll(string(src), "\r\n", "\n")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"test-pkg": `go test "$@"`,
		"dist": "os=$(go env GOOS)\n" +
			"arch=$(go env GOARCH)\n" +
			"ext=\"\"\n" +
			"if [ \"$os\" = windows ]; then ext=.exe; fi\n" +
			"CGO_ENABLED=0 go build -trimpath -ldflags=\"-s -w\" -o \"dist/made-$os-$arch$ext\" .",
		"vulncheck": "version=v1.10.0\n" +
			"tmp=$(mktemp -d)\n" +
			"trap 'rm -rf \"$tmp\"' EXIT\n" +
			"# Build govulncheck for this machine even if GOOS/GOARCH are exported: the scan\n" +
			"# below sets GOOS/GOARCH per target, which must not cross-compile the scanner itself.\n" +
			"env -u GOOS -u GOARCH GOBIN=\"$tmp\" go install \"golang.org/x/vuln/cmd/govulncheck@$version\"\n" +
			"status=0\n" +
			"for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do\n" +
			"  echo \"== $target\"\n" +
			"  GOOS=${target%/*} GOARCH=${target#*/} \"$tmp/govulncheck\" ./... || status=1\n" +
			"done\n" +
			"exit \"$status\"",
	}
	for _, tk := range tasks {
		script, ok := want[tk.Name]
		if !ok {
			continue
		}
		delete(want, tk.Name)
		if tk.Lang != "bash" {
			t.Errorf("task %q: lang = %q, want bash", tk.Name, tk.Lang)
		}
		if got := strings.TrimRight(tk.Script, "\n"); got != script {
			t.Errorf("task %q script changed; CI depends on it:\ngot:\n%s\nwant:\n%s", tk.Name, got, script)
		}
	}
	for name := range want {
		t.Errorf("task %q is missing from Madefile.md; CI runs it", name)
	}
}

// TestCIUnixStepsCoverAllPackages fails when a package from `go list ./...` is in no
// unix test step of ci.yml. On Linux and macOS CI runs one made test-pkg step per
// package group (only Windows runs ./...), so a package left out of every step never
// runs there, nor under -race (issue #182).
func TestCIUnixStepsCoverAllPackages(t *testing.T) {
	yml, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := unixTestPkgSteps(string(yml))
	if err != nil {
		t.Fatalf("ci.yml: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "list", "-f", "{{.Module.Path}} {{.ImportPath}}", "./...")
	cmd.Dir = ".."
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("go list ./...: %v\n%s", err, ee.Stderr)
		}
		t.Fatalf("go list ./...: %v", err)
	}
	var pkgs []string
	for line := range strings.Lines(string(out)) {
		mod, path, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			t.Fatalf("go list: unexpected line %q", line)
		}
		if path == mod {
			pkgs = append(pkgs, ".")
		} else {
			pkgs = append(pkgs, "./"+strings.TrimPrefix(path, mod+"/"))
		}
	}
	if len(pkgs) == 0 {
		t.Fatal("go list ./... listed no packages")
	}
	if err := ciPackageCoverage(steps, pkgs); err != nil {
		t.Errorf("ci.yml unix test steps:\n%v", err)
	}
}

// ciStep is one step of ci.yml's test job that runs made test-pkg.
type ciStep struct {
	name string
	pkgs []string // the package arguments of made test-pkg
}

// unixTestPkgSteps returns the steps of the test job in a GitHub Actions workflow
// that run made test-pkg. It reads the file line by line rather than as YAML, so it
// errors out, rather than finding nothing, when the job or steps are not laid out as
// ci.yml lays them out (2-space job keys, steps at 6, step keys at 8). It also
// errors when such a step does not run on Linux and macOS after an earlier step
// failed, names no package, or has a name that does not list its packages.
func unixTestPkgSteps(yml string) ([]ciStep, error) {
	lines := strings.Split(strings.ReplaceAll(yml, "\r\n", "\n"), "\n")
	start := slices.Index(lines, "  test:")
	if start < 0 {
		return nil, errors.New(`no "  test:" job`)
	}
	type rawStep struct{ name, cond, run string }
	var raw []rawStep
	inRun := false // inside a `run: |` block
	for _, line := range lines[start+1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent <= 2 && !strings.HasPrefix(trimmed, "#") {
			break // the next job, or the end of jobs:
		}
		if indent == 6 && strings.HasPrefix(trimmed, "- ") {
			raw = append(raw, rawStep{})
			trimmed, indent = strings.TrimSpace(trimmed[2:]), 8
		}
		if len(raw) == 0 {
			continue
		}
		cur := &raw[len(raw)-1]
		if inRun && indent > 8 {
			cur.run += "\n" + trimmed
			continue
		}
		inRun = false
		if indent != 8 {
			continue
		}
		key, value, _ := strings.Cut(trimmed, ":")
		value = strings.TrimSpace(value)
		switch key {
		case "name":
			cur.name = value
		case "if":
			cur.cond = value
		case "run":
			// A block scalar: |, >, or either with a chomping or indent indicator
			// (|-, |+, >-, |2, …). Its lines follow, indented deeper.
			if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
				inRun = true
			} else {
				cur.run = value
			}
		}
	}

	var steps []ciStep
	var errs []error
	for _, r := range raw {
		// Every made test-pkg line counts; a commented-out one does not run, so it
		// must not count as covering its packages.
		step := ciStep{name: r.name}
		found := false
		for line := range strings.Lines(r.run) {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") {
				continue
			}
			_, args, ok := strings.Cut(line, "made test-pkg")
			if !ok {
				continue
			}
			found = true
			for _, f := range strings.Fields(args) {
				if f == "." || strings.HasPrefix(f, "./") {
					step.pkgs = append(step.pkgs, f)
				}
			}
		}
		if !found {
			continue
		}
		if !strings.Contains(r.cond, "!cancelled()") || !strings.Contains(r.cond, "runner.os != 'Windows'") {
			errs = append(errs, fmt.Errorf("step %q: if: %q, want it to contain !cancelled() and runner.os != 'Windows'", r.name, r.cond))
		}
		if len(step.pkgs) == 0 {
			errs = append(errs, fmt.Errorf("step %q: made test-pkg names no package (. or ./dir)", r.name))
		}
		for _, p := range step.pkgs {
			if !slices.Contains(strings.Fields(r.name), p) {
				errs = append(errs, fmt.Errorf("step %q: name does not list its package %s", r.name, p))
			}
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		errs = append(errs, errors.New("the test job has no made test-pkg step"))
	}
	return steps, errors.Join(errs...)
}

// ciPackageCoverage reports each package of pkgs that no step tests, each package a
// step tests that is not in pkgs, and each package that more than one step tests.
func ciPackageCoverage(steps []ciStep, pkgs []string) error {
	var errs []error
	in := map[string]string{} // package -> the step that tests it
	for _, s := range steps {
		for _, p := range s.pkgs {
			if prev, dup := in[p]; dup {
				errs = append(errs, fmt.Errorf("%s is in two steps: %q and %q", p, prev, s.name))
				continue
			}
			in[p] = s.name
			if !slices.Contains(pkgs, p) {
				errs = append(errs, fmt.Errorf("step %q tests %s, which go list ./... does not list", s.name, p))
			}
		}
	}
	for _, p := range pkgs {
		if _, ok := in[p]; !ok {
			errs = append(errs, fmt.Errorf("%s is in no unix test step: add it to one", p))
		}
	}
	return errors.Join(errs...)
}

// TestUnixTestPkgSteps checks the ci.yml reader and the coverage check on small
// workflows, so TestCIUnixStepsCoverAllPackages cannot pass because the reader
// stopped seeing steps.
func TestUnixTestPkgSteps(t *testing.T) {
	const unixIf = "        if: ${{ !cancelled() && runner.os != 'Windows' }}\n"
	const head = "jobs:\n  lint:\n    steps:\n      - name: Test ./lint\n" + unixIf +
		"        run: made test-pkg ./lint\n" +
		"  test:\n    runs-on: x\n    steps:\n" +
		"      - uses: actions/checkout@0000000000000000000000000000000000000000 # v1\n" +
		"      - name: Run tests\n        if: runner.os == 'Windows'\n        run: go test ./...\n" +
		"      # a comment between steps\n"
	const tail = "  # a comment between jobs\n  build:\n    steps:\n      - name: Test ./build\n" + unixIf +
		"        run: made test-pkg ./build\n"
	tests := []struct {
		name    string
		steps   string // the test job's steps after head
		want    []ciStep
		wantErr string
	}{
		{
			name: "single-line and block run",
			steps: "      - name: Test ./a .\n" + unixIf + "        timeout-minutes: 8\n" +
				"        run: perl -e 'exec @ARGV' made test-pkg -v ${{ matrix.race }} -count=1 -timeout 5m ./a .\n" +
				"      - name: Test ./b\n" + unixIf + "        run: |\n" +
				"          set -e\n          made test-pkg -race ./b\n          echo ./not-a-pkg-arg\n",
			want: []ciStep{{"Test ./a .", []string{"./a", "."}}, {"Test ./b", []string{"./b"}}},
		},
		{
			name: "two invocations in one step",
			steps: "      - name: Test ./a ./b\n" + unixIf + "        run: |\n" +
				"          made test-pkg -v ./a\n          made test-pkg -race ./b\n",
			want: []ciStep{{"Test ./a ./b", []string{"./a", "./b"}}},
		},
		{
			name: "block scalar indicators",
			steps: "      - name: Test ./a\n" + unixIf + "        run: |-\n          made test-pkg ./a\n" +
				"      - name: Test ./b\n" + unixIf + "        run: |+\n          made test-pkg ./b\n" +
				"      - name: Test ./c\n" + unixIf + "        run: >\n          made test-pkg ./c\n" +
				"      - name: Test ./d\n" + unixIf + "        run: >-\n          made test-pkg ./d\n",
			want: []ciStep{
				{"Test ./a", []string{"./a"}}, {"Test ./b", []string{"./b"}},
				{"Test ./c", []string{"./c"}}, {"Test ./d", []string{"./d"}},
			},
		},
		{
			name: "commented-out invocation",
			steps: "      - name: Test ./a\n" + unixIf + "        run: |\n" +
				"          # made test-pkg ./b\n          made test-pkg ./a\n",
			want: []ciStep{{"Test ./a", []string{"./a"}}},
		},
		{
			name: "only a commented-out invocation",
			steps: "      - name: Test ./a\n" + unixIf + "        run: |\n" +
				"            # made test-pkg ./a\n          echo skipped\n",
			wantErr: "has no made test-pkg step",
		},
		{
			name:    "windows-only step",
			steps:   "      - name: Test ./a\n        if: runner.os == 'Windows'\n        run: made test-pkg ./a\n",
			wantErr: "want it to contain !cancelled()",
		},
		{
			name:    "step without !cancelled()",
			steps:   "      - name: Test ./a\n        if: runner.os != 'Windows'\n        run: made test-pkg ./a\n",
			wantErr: "want it to contain !cancelled()",
		},
		{
			name:    "name does not list a package",
			steps:   "      - name: Test ./a\n" + unixIf + "        run: made test-pkg ./a ./b\n",
			wantErr: "name does not list its package ./b",
		},
		{
			name:    "no package",
			steps:   "      - name: Test\n" + unixIf + "        run: made test-pkg -v\n",
			wantErr: "names no package",
		},
		{
			name:    "no test-pkg step",
			wantErr: "has no made test-pkg step",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, eol := range []string{"\n", "\r\n"} {
				yml := strings.ReplaceAll(head+tt.steps+tail, "\n", eol)
				got, err := unixTestPkgSteps(yml)
				if tt.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
						t.Errorf("eol %q: err = %v, want it to contain %q", eol, err, tt.wantErr)
					}
					continue
				}
				if err != nil {
					t.Fatalf("eol %q: %v", eol, err)
				}
				if !slices.EqualFunc(got, tt.want, func(a, b ciStep) bool {
					return a.name == b.name && slices.Equal(a.pkgs, b.pkgs)
				}) {
					t.Errorf("eol %q: steps = %+v, want %+v", eol, got, tt.want)
				}
			}
		})
	}
	if _, err := unixTestPkgSteps("jobs:\n  build:\n"); err == nil {
		t.Error("a workflow without a test job: err = nil, want an error")
	}

	steps := []ciStep{{"Test ./a .", []string{"./a", "."}}, {"Test ./b", []string{"./b"}}}
	if err := ciPackageCoverage(steps, []string{".", "./a", "./b"}); err != nil {
		t.Errorf("full coverage: %v", err)
	}
	for _, tt := range []struct {
		name    string
		steps   []ciStep
		pkgs    []string
		wantErr string
	}{
		{"missing package", steps, []string{".", "./a", "./b", "./c"}, "./c is in no unix test step"},
		{"stale package", steps, []string{".", "./a"}, `step "Test ./b" tests ./b, which go list`},
		{"duplicate package", append(slices.Clone(steps), ciStep{"Test ./a", []string{"./a"}}), []string{".", "./a", "./b"}, "./a is in two steps"},
	} {
		if err := ciPackageCoverage(tt.steps, tt.pkgs); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("%s: err = %v, want it to contain %q", tt.name, err, tt.wantErr)
		}
	}
}

func TestListFlags(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", madefileMD)
	base, _, code := runMade(t, dir)
	if code != 0 {
		t.Fatalf("no-arg list exit = %d", code)
	}
	for _, flag := range []string{"-l", "--list"} {
		stdout, stderr, c := runMade(t, dir, flag)
		if c != 0 {
			t.Fatalf("made %s exit = %d (stderr: %s)", flag, c, stderr)
		}
		if stdout != base {
			t.Errorf("made %s stdout = %q, want same as no-arg list %q", flag, stdout, base)
		}
	}
}

func TestUnknownTask(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", madefileMD)
	stdout, stderr, code := runMade(t, dir, "nope")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "unknown task") {
		t.Errorf("stderr = %q, want it to contain %q", stderr, "unknown task")
	}
	if !strings.Contains(stdout, "say-hello") {
		t.Errorf("stdout = %q, want it to contain the task list (%q)", stdout, "say-hello")
	}
}

func TestUnknownTaskSuggestion(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", madefileMD)
	stdout, stderr, code := runMade(t, dir, "say-helo")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if want := "made: unknown task \"say-helo\"\nmade: hint: did you mean \"say-hello\"?\n\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if !strings.HasPrefix(stdout, "Tasks in ") {
		t.Errorf("stdout = %q, want the task list", stdout)
	}
}

func TestMissingFile(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, ".git")) // repo boundary: keep the search inside dir
	_, stderr, code := runMade(t, dir)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	for _, want := range []string{"made: no Madefile.md found in ", "use -f", "made init"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

func TestNoTasks(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", proseMD)
	_, stderr, code := runMade(t, dir)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stderr, "no tasks found") {
		t.Errorf("stderr = %q, want it to contain %q", stderr, "no tasks found")
	}
}

func TestExitCodePropagation(t *testing.T) {
	requireBash(t)
	// Use two distinct codes to prove made returns the task's real exit code,
	// not a constant non-zero value.
	for _, want := range []int{3, 7} {
		content := fmt.Sprintf("### fail\n```bash\nexit %d\n```\n", want)
		dir := writeTasks(t, "Madefile.md", content)
		_, stderr, code := runMade(t, dir, "fail")
		if code != want {
			t.Errorf("exit = %d, want %d (stderr: %s)", code, want, stderr)
		}
	}
}

// TestSIGINTCancellation checks that a signal sent to made tears the task down and
// makes made exit with 128+n for that signal, as a shell would.
func TestSIGINTCancellation(t *testing.T) {
	requireBash(t)
	if runtime.GOOS == "windows" {
		t.Skip("os.Interrupt cannot be delivered to a child the same way on windows")
	}
	for _, tc := range []struct {
		name string
		sig  os.Signal
		want int
	}{
		{"SIGINT", os.Interrupt, 130},
		{"SIGTERM", syscall.SIGTERM, 143},
		{"SIGHUP", syscall.SIGHUP, 129},
		{"SIGQUIT", syscall.SIGQUIT, 131},
	} {
		t.Run(tc.name, func(t *testing.T) { checkCancellation(t, tc.sig, tc.want) })
	}
}

// checkCancellation starts a long task, sends sig to made once the task is running,
// and checks made exits promptly with code and the task did not finish.
func checkCancellation(t *testing.T, sig os.Signal, code int) {
	t.Helper()
	// "started" proves the task began; "done" must never appear once interrupted.
	content := "### long\n```bash\necho started; sleep 30; echo done\n```\n"
	dir := writeTasks(t, "Madefile.md", content)

	// Route stdout to a file, not a pipe: when made kills bash on SIGINT, the
	// orphaned `sleep` keeps the inherited stdout open, so a pipe would not EOF
	// until the sleep ends (~30s). A file lets exec pass the fd directly, so
	// cmd.Wait returns as soon as made itself exits, and we can read it anytime.
	outPath := filepath.Join(t.TempDir(), "out.txt")
	outFile, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create out file: %v", err)
	}
	defer func() { _ = outFile.Close() }()

	cmd := exec.CommandContext(t.Context(), madeBin, "long")
	cmd.Dir = dir
	cmd.Stdout = outFile

	output := func() string {
		b, _ := os.ReadFile(outPath)
		return string(b)
	}

	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatalf("start made: %v", err)
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()

	// Wait until the task has actually started running before interrupting.
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(output(), "started") {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("task never printed 'started'")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatalf("send %v: %v", sig, err)
	}

	select {
	case err := <-waitErr:
		if elapsed := time.Since(begin); elapsed > 10*time.Second {
			t.Errorf("made took %v to exit after %v; want well under the 30s sleep", elapsed, sig)
		}
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("made after %v: err = %v, want exit code %d", sig, err, code)
		}
		if ee.ExitCode() != code {
			t.Errorf("exit after %v = %d, want %d", sig, ee.ExitCode(), code)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("made did not exit within 10s of %v", sig)
	}

	got := output()
	if !strings.Contains(got, "started") {
		t.Errorf("output = %q, want it to contain %q", got, "started")
	}
	if strings.Contains(got, "done") {
		t.Errorf("output = %q, should not contain %q after cancellation", got, "done")
	}
}

// TestSignalledTaskExitCode checks that a task killed by signal n makes made exit
// with 128+n rather than 255.
func TestSignalledTaskExitCode(t *testing.T) {
	requireBash(t)
	if runtime.GOOS == "windows" {
		t.Skip("windows has no POSIX signals")
	}
	for _, tc := range []struct {
		name, script string
		want         int
	}{
		{"SIGKILL", "kill -KILL $$", 137},
		{"SIGPIPE", "kill -PIPE $$", 141},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeTasks(t, "Madefile.md", "### die\n```bash\n"+tc.script+"\n```\n")
			_, stderr, code := runMade(t, dir, "die")
			if code != tc.want {
				t.Errorf("exit = %d, want %d (stderr: %s)", code, tc.want, stderr)
			}
		})
	}

	// A task writing into a closed pipe dies of SIGPIPE, as in `made task | head -1`.
	t.Run("pipeline", func(t *testing.T) {
		dir := writeTasks(t, "Madefile.md", "### lines\n```bash\nyes\n```\n")
		script := `"$0" lines | head -1 >/dev/null; echo "${PIPESTATUS[0]}"`
		cmd := exec.CommandContext(t.Context(), "bash", "-c", script, madeBin)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("pipeline: %v", err)
		}
		if got := strings.TrimSpace(string(out)); got != "141" {
			t.Errorf("made exit in pipeline = %s, want 141", got)
		}
	})
}

func TestRunShFence(t *testing.T) {
	requireCmd(t, "sh")
	content := "### greet\n```sh\necho hi-from-sh\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	stdout, stderr, code := runMade(t, dir, "greet")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "hi-from-sh\n" {
		t.Errorf("stdout = %q, want %q", stdout, "hi-from-sh\n")
	}
}

func TestShellTaskFailsFast(t *testing.T) {
	requireBash(t)
	// A failing command stops the task: the next line must not run, and the task's
	// exit code is the failing command's, not the last command's.
	content := "### check\n```bash\nfalse\necho after-failure\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	stdout, stderr, code := runMade(t, dir, "check")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr: %s)", code, stderr)
	}
	if strings.Contains(stdout, "after-failure") {
		t.Errorf("stdout = %q; the command after the failure must not run", stdout)
	}
}

func TestShellTaskOptOut(t *testing.T) {
	requireBash(t)
	content := "### check\n```bash\nset +e\nfalse\necho after-failure\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	stdout, stderr, code := runMade(t, dir, "check")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stdout, "after-failure") {
		t.Errorf("stdout = %q, want it to contain %q after `set +e`", stdout, "after-failure")
	}
}

func TestRunPythonFence(t *testing.T) {
	requireCmd(t, "python3")
	// A python fence proves a non-shell interpreter is actually used: this body is
	// valid Python and would fail under bash.
	content := "### pytask\n```python\nprint('hi-from-python')\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	stdout, stderr, code := runMade(t, dir, "pytask")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	// Python's text-mode stdout emits CRLF on Windows; normalize before comparing.
	if got := strings.ReplaceAll(stdout, "\r\n", "\n"); got != "hi-from-python\n" {
		t.Errorf("stdout = %q, want %q", stdout, "hi-from-python\n")
	}
}

func TestUnsupportedLanguageFails(t *testing.T) {
	content := "### data\n```yaml\nkey: value\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	_, stderr, code := runMade(t, dir, "data")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stderr, "unsupported language") {
		t.Errorf("stderr = %q, want it to contain %q", stderr, "unsupported language")
	}
}

func TestCheckReportsProblems(t *testing.T) {
	content := "### data\n```yaml\nkey: value\n```\n### data\n```bash\necho\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	stdout, stderr, code := runMade(t, dir, "--check")
	want := "Madefile.md:2: error: unsupported-language: task \"data\" uses \"yaml\"; supported: "
	if code != 1 || !strings.HasPrefix(stdout, want) || stderr != "" {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q; want 1 and stdout starting %q", code, stdout, stderr, want)
	}
	for _, s := range []string{"Madefile.md:5: error: duplicate-task: ", "2 problems (2 errors, 0 warnings)\n"} {
		if !strings.Contains(stdout, s) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, s)
		}
	}

	clean := writeTasks(t, "Madefile.md", "### ok\n```bash\necho ok\n```\n")
	if stdout, stderr, code := runMade(t, clean, "--check", "--strict"); code != 0 || stdout != "" || stderr != "" {
		t.Errorf("clean file: exit = %d, stdout = %q, stderr = %q; want 0 and no output", code, stdout, stderr)
	}
}

// TestMachineReadableOutput runs the built binary with each --format: the JSON
// decodes, and github lines are workflow commands with the path relative to the
// workspace. Exit codes match the text format.
func TestMachineReadableOutput(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", "### say-hello\nGreets.\n```bash\necho hi\n```\n### data\n```yaml\nk: v\n```\n")

	stdout, stderr, code := runMade(t, dir, "-l", "--json")
	var list struct {
		Version int    `json:"version"`
		File    string `json:"file"`
		Tasks   []struct {
			Name, Description, Language string
			Line                        int
		} `json:"tasks"`
	}
	if code != 0 || stderr != "" {
		t.Fatalf("-l --json: exit = %d, stderr = %q", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		t.Fatalf("-l --json: %v in %q", err, stdout)
	}
	if list.Version != 1 || list.File != "Madefile.md" || len(list.Tasks) != 2 ||
		list.Tasks[0].Name != "say-hello" || list.Tasks[0].Description != "Greets." || list.Tasks[0].Language != "bash" || list.Tasks[0].Line != 1 {
		t.Errorf("-l --json = %+v", list)
	}

	stdout, stderr, code = runMade(t, dir, "--check", "--format", "json")
	var check struct {
		Version, Errors, Warnings int
		Diagnostics               []struct {
			Line                    int
			Severity, Rule, Message string
		}
	}
	if code != 1 || stderr != "" {
		t.Fatalf("--check --format json: exit = %d, stderr = %q, want 1", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &check); err != nil {
		t.Fatalf("--check --format json: %v in %q", err, stdout)
	}
	if check.Version != 1 || check.Errors != 1 || len(check.Diagnostics) != 1 || check.Diagnostics[0].Rule != "unsupported-language" || check.Diagnostics[0].Line != 7 {
		t.Errorf("--check --format json = %+v", check)
	}

	stdout, stderr, code = runMadeEnv(t, filepath.Dir(dir), []string{"GITHUB_WORKSPACE=" + filepath.Dir(dir)},
		"--check", "--format", "github", "-f", filepath.Join(filepath.Base(dir), "Madefile.md"))
	want := "::error file=" + filepath.Base(dir) + "/Madefile.md,line=7,title=made%3A unsupported-language::task \"data\" uses \"yaml\""
	if code != 1 || stderr != "" || !strings.HasPrefix(stdout, want) || !strings.HasSuffix(stdout, "\n1 problem (1 error, 0 warnings)\n") {
		t.Errorf("--check --format github: exit = %d, stdout = %q, stderr = %q; want 1 and stdout starting %q", code, stdout, stderr, want)
	}

	if _, stderr, code = runMade(t, dir, "--json", "say-hello"); code != 2 || !strings.Contains(stderr, "--json cannot be used when running a task") {
		t.Errorf("--json say-hello: exit = %d, stderr = %q; want 2", code, stderr)
	}
}

func TestDuplicateTaskRunsFirstWithWarning(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", "### dup\n```bash\necho first\n```\n\n### dup\n```bash\necho second\n```\n")
	stdout, stderr, code := runMade(t, dir, "dup")
	want := `made: task "dup" is defined again at line 6; only the first (line 1) runs` + "\n"
	if code != 0 || stdout != "first\n" || stderr != want {
		t.Errorf("exit = %d, stdout = %q, stderr = %q; want 0, %q and %q", code, stdout, stderr, "first\n", want)
	}
}

func TestCheckStrictAcceptsInlineMarkupName(t *testing.T) {
	dir := writeTasks(t, "Madefile.md", "### `build`\n```bash\necho ok\n```\n")
	if stdout, stderr, code := runMade(t, dir, "--check", "--strict"); code != 0 || stdout != "" || stderr != "" {
		t.Errorf("exit = %d, stdout = %q, stderr = %q; want 0 and no output", code, stdout, stderr)
	}
}

func TestMissingInterpreterFails(t *testing.T) {
	content := "### pytask\n```python\nprint('hi')\n```\n"
	dir := writeTasks(t, "Madefile.md", content)
	// An empty PATH makes python3 unresolvable; madeBin is absolute so it still runs.
	_, stderr, code := runMadeEnv(t, dir, []string{"PATH=" + t.TempDir()}, "pytask")
	if code != 127 {
		t.Fatalf("exit = %d, want 127 (stderr: %s)", code, stderr)
	}
	for _, want := range []string{`neither "python3" nor "python" was found on PATH`, `task "pytask"`} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

// TestRelativePathInterpreter checks that a bash in the task's directory, reached
// through a "." PATH entry, is never run: the absolute entry's bash runs instead, and
// with none the run and --check --host both report bash as not found.
func TestRelativePathInterpreter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bash is a shell script")
	}
	requireBash(t)
	realBash, err := exec.LookPath("bash")
	if err != nil || !filepath.IsAbs(realBash) {
		t.Skipf("bash is not found through an absolute PATH entry (%q, %v)", realBash, err)
	}
	dir := writeTasks(t, "Madefile.md", "### t\n```bash\necho real\n```\n")
	fake := filepath.Join(dir, "bash")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho FAKE\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	sep := string(os.PathListSeparator)

	found := []string{"PATH=." + sep + filepath.Dir(realBash)}
	if stdout, stderr, code := runMadeEnv(t, dir, found, "t"); code != 0 || stdout != "real\n" {
		t.Errorf("run: exit = %d, stdout = %q, stderr = %q; want 0 and %q", code, stdout, stderr, "real\n")
	}
	if stdout, stderr, code := runMadeEnv(t, dir, found, "--check", "--host"); code != 0 {
		t.Errorf("--check --host: exit = %d, stdout = %q, stderr = %q; want 0", code, stdout, stderr)
	}

	missing := []string{"PATH=." + sep + t.TempDir()}
	_, stderr, code := runMadeEnv(t, dir, missing, "t")
	if code != 127 {
		t.Errorf("run: exit = %d, want 127 (stderr: %s)", code, stderr)
	}
	want := []string{`"bash" was not found on PATH`, `task "t"`, `language "bash"`}
	for _, w := range want {
		if !strings.Contains(stderr, w) {
			t.Errorf("run: stderr = %q, want it to contain %q", stderr, w)
		}
	}
	stdout, checkErr, code := runMadeEnv(t, dir, missing, "--check", "--host")
	if code != 1 || !strings.Contains(stdout, "interpreter-not-found: ") {
		t.Errorf("--check --host: exit = %d, stdout = %q, stderr = %q; want 1 and interpreter-not-found", code, stdout, checkErr)
	}
	for _, w := range want {
		if !strings.Contains(stdout, w) {
			t.Errorf("--check --host: stdout = %q, want it to contain %q", stdout, w)
		}
	}
	for _, out := range []string{stderr, stdout} {
		if strings.Contains(out, "relative to current directory") || strings.Contains(out, "FAKE") {
			t.Errorf("output = %q, want neither exec.ErrDot nor the fake bash", out)
		}
	}
}

// TestFishSyntaxErrorExit127 checks that a fish syntax error exits 127, like a missing
// interpreter, but is told apart by fish's own message.
func TestFishSyntaxErrorExit127(t *testing.T) {
	requireCmd(t, "fish")
	dir := writeTasks(t, "Madefile.md", "### bad\n```fish\necho (\n```\n")
	_, stderr, code := runMade(t, dir, "bad")
	if code != 127 {
		t.Fatalf("exit = %d, want 127 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stderr, "fish:") {
		t.Errorf("stderr = %q, want it to contain %q", stderr, "fish:")
	}
	if strings.Contains(stderr, "was not found on PATH") {
		t.Errorf("stderr = %q, want no missing-interpreter message", stderr)
	}
}

func TestVersionFlag(t *testing.T) {
	dir := t.TempDir() // empty: no Madefile — --version must not require a task file
	for _, flag := range []string{"--version", "-V"} {
		stdout, stderr, code := runMade(t, dir, flag)
		if code != 0 {
			t.Fatalf("made %s exit = %d, want 0 (stderr: %s)", flag, code, stderr)
		}
		if !strings.HasPrefix(stdout, "made ") || strings.TrimSpace(stdout) == "made" {
			t.Errorf("made %s stdout = %q, want a non-empty %q line", flag, stdout, "made <version>")
		}
	}
}

// TestSkillFlag checks that the built binary prints the agent skill with no task
// file, and nothing on stderr, so `made --skill > SKILL.md` writes only the skill.
func TestSkillFlag(t *testing.T) {
	dir := t.TempDir() // empty: no Madefile
	stdout, stderr, code := runMade(t, dir, "--skill")
	if code != 0 || stderr != "" {
		t.Fatalf("made --skill exit = %d, stderr %q; want 0 and empty", code, stderr)
	}
	if !strings.HasPrefix(stdout, "---\nname: made\n") || !strings.Contains(stdout, "\nmetadata:\n  version: \"") {
		t.Errorf("made --skill stdout does not start with the skill frontmatter:\n%.300s", stdout)
	}
}

// TestSIGHUPIgnoredKeepsTask checks that made started with SIGHUP ignored, as under
// nohup, does not subscribe to it: a hangup must leave the task running to the end.
func TestSIGHUPIgnoredKeepsTask(t *testing.T) {
	requireBash(t)
	if runtime.GOOS == "windows" {
		t.Skip("SIGHUP is unix-only")
	}

	content := "### long\n```bash\necho started; sleep 2; echo done\n```\n"
	dir := writeTasks(t, "Madefile.md", content)

	outPath := filepath.Join(t.TempDir(), "out.txt")
	outFile, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create out file: %v", err)
	}
	defer func() { _ = outFile.Close() }()

	// exec keeps the pid and the ignored disposition, so cmd.Process is made itself.
	cmd := exec.CommandContext(t.Context(), "bash", "-c", `trap "" HUP; exec "$0" long`, madeBin)
	cmd.Dir = dir
	cmd.Stdout = outFile
	output := func() string {
		b, _ := os.ReadFile(outPath)
		return string(b)
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start made: %v", err)
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(output(), "started") {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("task never printed 'started'")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatalf("send SIGHUP: %v", err)
	}
	select {
	case err := <-waitErr:
		if err != nil {
			t.Errorf("made under an ignored SIGHUP: err = %v, want exit 0", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("made did not exit within 10s")
	}
	if got := output(); !strings.Contains(got, "done") {
		t.Errorf("output = %q, want the task to finish and print %q", got, "done")
	}
}

// TestIgnoredINTQUITStayIgnored checks that made started with SIGINT and SIGQUIT
// ignored, as a background job of a non-interactive shell is, keeps them ignored for
// itself and the task: neither made nor the task's shell is stopped by them.
func TestIgnoredINTQUITStayIgnored(t *testing.T) {
	requireBash(t)
	if runtime.GOOS == "windows" {
		t.Skip("SIGQUIT is unix-only")
	}
	content := "### long\n```bash\nkill -INT $$\nkill -QUIT $$\necho started\nsleep 1\necho done\n```\n"
	dir := writeTasks(t, "Madefile.md", content)

	outPath := filepath.Join(t.TempDir(), "out.txt")
	outFile, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create out file: %v", err)
	}
	defer func() { _ = outFile.Close() }()

	// exec keeps the pid and the ignored dispositions, so cmd.Process is made itself.
	cmd := exec.CommandContext(t.Context(), "bash", "-c", `trap "" INT QUIT; exec "$0" long`, madeBin)
	cmd.Dir = dir
	cmd.Stdout = outFile
	output := func() string {
		b, _ := os.ReadFile(outPath)
		return string(b)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start made: %v", err)
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(output(), "started") {
		select {
		case err := <-waitErr:
			t.Fatalf("made exited before the task printed 'started' (err %v, output %q)", err, output())
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("task never printed 'started'")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGQUIT} {
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatalf("send %v: %v", sig, err)
		}
	}
	select {
	case err := <-waitErr:
		if err != nil {
			t.Errorf("made under ignored SIGINT and SIGQUIT: err = %v, want exit 0", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("made did not exit within 10s")
	}
	if got := output(); !strings.Contains(got, "done") {
		t.Errorf("output = %q, want the task to finish and print %q", got, "done")
	}
}

// catMarkerMD defines a task that prints marker.txt relative to its working directory,
// which reveals where the script ran without depending on how paths are spelled.
const catMarkerMD = "### where\n```bash\ncat marker.txt\n```\n"

// writeFile writes content to path, creating parent directories as needed.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// subdirLayout creates dir/sub/tasks.md (catMarkerMD) with markers in dir and dir/sub.
func subdirLayout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "sub", "tasks.md"), catMarkerMD)
	writeFile(t, filepath.Join(dir, "sub", "marker.txt"), "in-sub\n")
	writeFile(t, filepath.Join(dir, "marker.txt"), "in-cwd\n")
	return dir
}

func TestRunsInTaskFileDir(t *testing.T) {
	requireBash(t)
	dir := subdirLayout(t)
	stdout, stderr, code := runMade(t, dir, "-f", filepath.Join("sub", "tasks.md"), "where")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "in-sub\n" {
		t.Errorf("stdout = %q, want %q", stdout, "in-sub\n")
	}
}

func TestNoChdirRunsInCwd(t *testing.T) {
	requireBash(t)
	dir := subdirLayout(t)
	stdout, stderr, code := runMade(t, dir, "--no-chdir", "-f", filepath.Join("sub", "tasks.md"), "where")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "in-cwd\n" {
		t.Errorf("stdout = %q, want %q", stdout, "in-cwd\n")
	}
}

func TestFindsMadefileInParent(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Madefile.md"), catMarkerMD)
	writeFile(t, filepath.Join(dir, "marker.txt"), "in-root\n")
	nested := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runMade(t, nested, "where")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "in-root\n" {
		t.Errorf("stdout = %q, want %q", stdout, "in-root\n")
	}
	// The Madefile came from a parent directory, so made names it on stderr.
	if !strings.Contains(stderr, "made: using ") || !strings.Contains(stderr, "Madefile.md") {
		t.Errorf("stderr = %q, want a %q line naming the Madefile", stderr, "made: using")
	}
}

func TestNoUsingLineForMadefileInCwd(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Madefile.md"), catMarkerMD)
	writeFile(t, filepath.Join(dir, "marker.txt"), "here\n")
	_, stderr, code := runMade(t, dir, "where")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestExplicitFileNotSearchedUpward(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Madefile.md"), catMarkerMD)
	nested := filepath.Join(dir, "a")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runMade(t, nested, "-f", "Madefile.md", "where")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stderr, "cannot read") {
		t.Errorf("stderr = %q, want it to contain %q", stderr, "cannot read")
	}
}

func TestTaskArgsPassthrough(t *testing.T) {
	requireBash(t)
	content := "### echo-args\n```bash\nprintf '%s\\n' \"$@\"\n```\n"
	dir := writeTasks(t, "tasks.md", content)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"none", nil, "\n"}, // printf with no args still prints one empty line
		{"plain", []string{"a", "b c"}, "a\nb c\n"},
		{"dash args without separator", []string{"-x", "--flag"}, "-x\n--flag\n"},
		{"separator stripped", []string{"--", "-x"}, "-x\n"},
		{"only first separator stripped", []string{"--", "--"}, "--\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-f", "tasks.md", "echo-args"}, tc.args...)
			stdout, stderr, code := runMade(t, dir, args...)
			if code != 0 {
				t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
			}
			if stdout != tc.want {
				t.Errorf("stdout = %q, want %q", stdout, tc.want)
			}
		})
	}
}

// mkdir creates path and its parents.
func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

// requireCaseSensitiveFS skips the test when dir's filesystem folds case, where
// Madefile.md and madefile.md cannot coexist.
func requireCaseSensitiveFS(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "case-probe"), "")
	if _, err := os.Stat(filepath.Join(dir, "CASE-PROBE")); err == nil {
		t.Skip("case-insensitive filesystem; skipping")
	}
}

func TestReadmeNotDiscovered(t *testing.T) {
	dir := writeTasks(t, "README.md", madefileMD)
	mkdir(t, filepath.Join(dir, ".git"))

	_, stderr, code := runMade(t, dir, "say-hello")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stderr, "no Madefile.md found") || !strings.Contains(stderr, "-f") {
		t.Errorf("stderr = %q, want a not-found error with a -f hint", stderr)
	}

	stdout, stderr, code := runMade(t, dir, "-f", "README.md", "-l")
	if code != 0 {
		t.Fatalf("-f README.md: exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stdout, "say-hello") {
		t.Errorf("stdout = %q, want it to list %q", stdout, "say-hello")
	}
}

func TestNestedMadefileShadowsRoot(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, ".git"))
	writeFile(t, filepath.Join(dir, "Madefile.md"), catMarkerMD)
	writeFile(t, filepath.Join(dir, "marker.txt"), "in-root\n")
	writeFile(t, filepath.Join(dir, "pkg", "Madefile.md"), catMarkerMD)
	writeFile(t, filepath.Join(dir, "pkg", "marker.txt"), "in-pkg\n")
	nested := filepath.Join(dir, "pkg", "sub")
	mkdir(t, nested)

	stdout, stderr, code := runMade(t, nested, "where")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "in-pkg\n" {
		t.Errorf("stdout = %q, want %q", stdout, "in-pkg\n")
	}
	want := filepath.Join("pkg", "Madefile.md") + "\n"
	if !strings.HasPrefix(stderr, "made: using ") || !strings.HasSuffix(stderr, want) {
		t.Errorf("stderr = %q, want a %q line naming %q", stderr, "made: using", want)
	}
}

func TestLowercaseMadefile(t *testing.T) {
	requireBash(t)
	dir := writeTasks(t, "madefile.md", madefileMD)
	mkdir(t, filepath.Join(dir, ".git"))
	stdout, stderr, code := runMade(t, dir, "say-hello")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "hello\n" {
		t.Errorf("stdout = %q, want %q", stdout, "hello\n")
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestGitBoundaryStopsSearch(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, path string)
	}{
		{"git directory", mkdir},
		{"git file", func(t *testing.T, path string) { writeFile(t, path, "gitdir: elsewhere\n") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeTasks(t, "Madefile.md", madefileMD)
			repo := filepath.Join(dir, "repo")
			tc.make(t, filepath.Join(repo, ".git"))
			_, stderr, code := runMade(t, repo, "-l")
			if code != 1 {
				t.Fatalf("exit = %d, want 1 (stderr: %s)", code, stderr)
			}
			if !strings.Contains(stderr, "no Madefile.md found") {
				t.Errorf("stderr = %q, want it to contain %q", stderr, "no Madefile.md found")
			}
		})
	}
}

func TestDuplicateMadefileWarns(t *testing.T) {
	dir := t.TempDir()
	requireCaseSensitiveFS(t, dir)
	mkdir(t, filepath.Join(dir, ".git"))
	writeFile(t, filepath.Join(dir, "Madefile.md"), madefileMD)
	writeFile(t, filepath.Join(dir, "madefile.md"), tasksMD)
	stdout, stderr, code := runMade(t, dir, "-l")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stdout, "say-hello") {
		t.Errorf("stdout = %q, want tasks from Madefile.md", stdout)
	}
	want := "made: using Madefile.md (also found madefile.md)"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

func TestDuplicateMadefileInParent(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	requireCaseSensitiveFS(t, dir)
	mkdir(t, filepath.Join(dir, ".git"))
	writeFile(t, filepath.Join(dir, "Madefile.md"), catMarkerMD)
	writeFile(t, filepath.Join(dir, "madefile.md"), tasksMD)
	writeFile(t, filepath.Join(dir, "marker.txt"), "in-root\n")
	nested := filepath.Join(dir, "a")
	mkdir(t, nested)

	stdout, stderr, code := runMade(t, nested, "where")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, stderr)
	}
	if stdout != "in-root\n" {
		t.Errorf("stdout = %q, want %q", stdout, "in-root\n")
	}
	// One line names both the parent path and the shadowed name.
	if n := strings.Count(stderr, "made: using "); n != 1 {
		t.Errorf("stderr = %q, want exactly one %q line, got %d", stderr, "made: using", n)
	}
	want := string(filepath.Separator) + "Madefile.md (also found madefile.md)\n"
	if !strings.HasSuffix(stderr, want) {
		t.Errorf("stderr = %q, want it to end with %q", stderr, want)
	}
}

// TestInit scaffolds a Madefile, then lists and runs its example task.
func TestInit(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, ".git")) // repo boundary: keep discovery inside dir

	stdout, stderr, code := runMade(t, dir, "init")
	if code != 0 || stdout != "made: created Madefile.md\n" {
		t.Fatalf("made init = (%d, %q), want (0, %q) (stderr: %s)", code, stdout, "made: created Madefile.md\n", stderr)
	}

	stdout, stderr, code = runMade(t, dir)
	if code != 0 || !strings.Contains(stdout, "hello") {
		t.Errorf("made = (%d, %q), want the hello task listed (stderr: %s)", code, stdout, stderr)
	}

	stdout, stderr, code = runMade(t, dir, "hello")
	if code != 0 || stdout != "hello\n" {
		t.Errorf("made hello = (%d, %q), want (0, %q) (stderr: %s)", code, stdout, "hello\n", stderr)
	}

	_, stderr, code = runMade(t, dir, "init")
	if code != 1 || !strings.Contains(stderr, "Madefile.md already exists") {
		t.Errorf("second made init = (%d, %q), want exit 1 and an already-exists error", code, stderr)
	}

	writeFile(t, filepath.Join(dir, "Madefile.md"), "### custom\n\n```bash\necho custom\n```\n")
	stdout, stderr, code = runMade(t, dir, "init", "--force")
	if code != 0 || stdout != "made: overwrote Madefile.md\n" {
		t.Errorf("made init --force = (%d, %q), want (0, %q) (stderr: %s)", code, stdout, "made: overwrote Madefile.md\n", stderr)
	}

	stdout, stderr, code = runMade(t, dir, "hello")
	if code != 0 || stdout != "hello\n" {
		t.Errorf("made hello after --force = (%d, %q), want (0, %q) (stderr: %s)", code, stdout, "hello\n", stderr)
	}

	if _, _, code = runMade(t, dir, "custom"); code == 0 {
		t.Error("made custom after --force exited 0, want the custom task gone")
	}
}

func TestFileFromStdinPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/stdin needs Unix")
	}
	for _, args := range [][]string{{"-f", "/dev/stdin", "-l"}, {"--check", "-f", "/dev/stdin"}} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		cmd := exec.CommandContext(ctx, madeBin, args...)
		cmd.Dir = t.TempDir()
		cmd.Stdin = strings.NewReader(tasksMD)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		cancel()
		if err != nil {
			t.Errorf("made %q: %v (stderr: %s)", args, err, &stderr)
		}
		if args[0] == "-f" && !strings.Contains(stdout.String(), "greet") {
			t.Errorf("made %q stdout = %q, want it to list greet", args, &stdout)
		}
	}
}

// TestPipedFileRunsInCurrentDir checks that a task read from a pipe runs in the
// current directory, not in the pipe's (/dev).
func TestPipedFileRunsInCurrentDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/stdin needs Unix")
	}
	dir := t.TempDir()
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, madeBin, "-f", "/dev/stdin", "where")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("### where\n```bash\npwd -P\n```\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("made -f /dev/stdin where: %v (stderr: %s)", err, &stderr)
	}
	if got := strings.TrimSpace(stdout.String()); got != want {
		t.Errorf("task ran in %q, want the current directory %q", got, want)
	}
}

func TestListDoesNotHangOnFIFOMadefile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("FIFOs are not supported on Windows")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.MkFIFO(t, filepath.Join(dir, "Madefile.md"))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, madeBin, "-l")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("made -l hung on a FIFO Madefile.md")
	}
	if err == nil {
		t.Errorf("made -l on FIFO Madefile exited 0, want failure")
	}
	if !strings.Contains(stderr.String(), "no Madefile.md found") {
		t.Errorf("stderr = %q, want no Madefile.md found", stderr.String())
	}
}
