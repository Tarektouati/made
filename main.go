// Command made is a Markdown-driven task runner.
//
// Tasks are H3 headings in a Markdown file (the nearest Madefile.md by default), each
// followed by a fenced code block. `made <task> [args...]` runs that block with args
// as its positional parameters; `made` with no task lists them. `made init` writes a
// starter Madefile.md in the current directory, `made completion <shell>` prints a
// bash, zsh or fish completion script, and `made self-update` replaces made with the
// latest release.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/Tarektouati/made/internal/completion"
	"github.com/Tarektouati/made/internal/discover"
	"github.com/Tarektouati/made/internal/display"
	"github.com/Tarektouati/made/internal/lint"
	"github.com/Tarektouati/made/internal/parser"
	"github.com/Tarektouati/made/internal/runner"
	"github.com/Tarektouati/made/internal/selfupdate"
	"github.com/Tarektouati/made/internal/skill"
	"github.com/Tarektouati/made/internal/task"
	"github.com/Tarektouati/made/internal/updatecheck"
	"golang.org/x/term"
)

// parseTimeout bounds how long made waits for the Markdown parser. goldmark's cost
// grows faster than linearly on some input (unclosed links, mixed emphasis), so a
// small hostile Madefile could otherwise stall made -l or tab completion. Real
// Madefiles parse in milliseconds. It is below the completion scripts' 2s timeout,
// so made reports the problem itself. Tests shorten it.
var parseTimeout = 1500 * time.Millisecond

// parseTimeoutError reports that parsing took longer than parseTimeout.
type parseTimeoutError struct{ limit time.Duration }

func (e parseTimeoutError) Error() string {
	return fmt.Sprintf("parsing took longer than %v", e.limit)
}

// withinParseTimeout runs parse and returns its result, or a parseTimeoutError if it
// does not finish within parseTimeout. goldmark cannot be cancelled, so a parse that
// times out keeps running in its goroutine until made exits.
func withinParseTimeout[T any](parse func() T) (T, error) {
	done := make(chan T, 1)
	go func() { done <- parse() }()
	timer := time.NewTimer(parseTimeout)
	defer timer.Stop()
	select {
	case v := <-done:
		return v, nil
	case <-timer.C:
		var zero T
		return zero, parseTimeoutError{parseTimeout}
	}
}

// version is set at release time via -ldflags "-X main.version=<version>", with or
// without the leading "v".
var version = ""

// resolveVersion reports the build version: the ldflags-injected value if present,
// otherwise the module version from the build info (e.g. a `go install …@v1.2.3`),
// falling back to "dev" for local builds.
func resolveVersion() string {
	if version != "" {
		return normalizeVersion(version)
	}
	if info, ok := debug.ReadBuildInfo(); ok &&
		info.Main.Version != "" && info.Main.Version != "(devel)" {
		return normalizeVersion(info.Main.Version)
	}
	return "dev"
}

// normalizeVersion gives ldflags and build-info versions one format: a leading "v"
// before a numeric version (goreleaser strips it from .Version; Go module versions keep it).
func normalizeVersion(v string) string {
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}

// updateCacheDir returns the directory of the new-version notice's cache; tests
// replace it.
var updateCacheDir = func() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "made"), nil
}

// updateTimeout bounds the background release check; tests lengthen it.
var updateTimeout = time.Second

// isTerminal reports whether w is a terminal; tests replace it.
var isTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// startUpdateCheck starts the new-version check (see package updatecheck), or returns
// nil when the user opted out, in CI, when stdout or stderr is not a terminal, and for
// builds that are not a release.
func startUpdateCheck(stdout, stderr io.Writer) *updatecheck.Check {
	if os.Getenv("MADE_NO_UPDATE_CHECK") != "" || os.Getenv("NO_UPDATE_NOTIFIER") != "" {
		return nil
	}
	if _, ci := os.LookupEnv("CI"); ci {
		return nil
	}
	if !isTerminal(stdout) || !isTerminal(stderr) {
		return nil
	}
	v := resolveVersion()
	if !selfupdate.IsRelease(v) {
		return nil
	}
	dir, err := updateCacheDir()
	if err != nil {
		return nil
	}
	return updatecheck.Start(updatecheck.Config{
		Current:  v,
		Method:   selfupdate.Detect(detectInstall(v, version != "")),
		Client:   selfupdate.Client{BaseURL: selfUpdateBaseURL},
		CacheDir: dir,
		Timeout:  updateTimeout,
	})
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run holds the program logic and returns the process exit code so deferred cleanup
// and a single os.Exit site stay together. args excludes the program name. made's own
// output goes to stdout and stderr; a task's process still inherits the real
// os.Stdin/os.Stdout/os.Stderr.
func run(args []string, stdout, stderr io.Writer) int {
	var file string
	var list bool
	var showVersion bool
	var noChdir bool
	var listNames bool
	var check bool
	var strict bool
	var host bool
	var dryRun bool
	var timeout string
	var format string
	var jsonOut bool
	var printSkill bool
	var envFile envFileFlag
	fs := flag.NewFlagSet("made", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // parse errors are reported by flagError
	fs.StringVar(&file, "file", "", "Markdown file to read tasks from (default: nearest Madefile.md, searched up to the repository root, or $HOME or the filesystem root outside a repository)")
	fs.StringVar(&file, "f", "", "shorthand for --file")
	fs.Var(&envFile, "env-file", "load variables for the task from a .env file; variables already set win")
	fs.BoolVar(&noChdir, "no-chdir", false, "run the task in the current directory instead of the task file's directory")
	fs.BoolVar(&dryRun, "dry-run", false, "print what the task would run (file, directory, interpreter, arguments, script) without running it")
	fs.StringVar(&timeout, "timeout", "", "stop the task if it runs longer than this (such as 30s, 5m or 1h30m) and exit with 124")
	fs.BoolVar(&check, "check", false, "check the task file for problems instead of running a task")
	fs.BoolVar(&strict, "strict", false, "with --check, fail on warnings too")
	fs.BoolVar(&host, "host", false, "with --check, also check that each task's interpreter is on PATH")
	fs.StringVar(&format, "format", "", "with --list or --check, print as text (the default), json, or github (--check only)")
	fs.BoolVar(&jsonOut, "json", false, "shorthand for --format json")
	fs.BoolVar(&list, "list", false, "list available tasks")
	fs.BoolVar(&list, "l", false, "shorthand for --list")
	fs.BoolVar(&showVersion, "version", false, "print version and exit")
	fs.BoolVar(&showVersion, "V", false, "shorthand for --version")
	fs.BoolVar(&printSkill, "skill", false, "print a SKILL.md that teaches AI coding agents to use made, and exit")
	// list-names is for the completion scripts and stays out of the usage text.
	fs.BoolVar(&listNames, "list-names", false, "print task names and descriptions, tab-separated, one per line")
	// The usage is printed below so that help can go to stdout.
	fs.Usage = func() {}
	if err := fs.Parse(args); err != nil {
		// Keep the exit codes flag.ExitOnError used: 0 for -h/-help, 2 for a bad flag.
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout, fs)
			return 0
		}
		fmt.Fprintf(stderr, "made: %s (see made --help)\n", flagError(fs, args, err))
		return 2
	}

	// --skill needs no task file, so it skips the parent Madefile check and the
	// new-version notice. It stands alone, so a redirect to SKILL.md never holds
	// anything else.
	if printSkill {
		if f := firstSetFlag(fs, "skill"); f != "" {
			fmt.Fprintf(stderr, "made: --skill cannot be used with %s\n", f)
			return 2
		}
		if fs.NArg() > 0 {
			fmt.Fprintln(stderr, "made: --skill takes no arguments")
			return 2
		}
		// A partly written SKILL.md must not pass for a whole one.
		if _, err := stdout.Write(skill.Render(resolveVersion())); err != nil {
			fmt.Fprintf(stderr, "made: writing skill: %s\n", display.EscapeErr(err))
			return 1
		}
		return 0
	}

	if msg := envFile.usageError(); msg != "" {
		fmt.Fprintf(stderr, "made: %s\n", msg)
		return 2
	}
	if strict && !check {
		fmt.Fprintln(stderr, "made: --strict requires --check")
		return 2
	}
	if host && !check {
		fmt.Fprintln(stderr, "made: --host requires --check")
		return 2
	}
	outFormat, formatFlag, msg := resolveFormat(fs, format, jsonOut)
	// With --dry-run, a format flag is reported below with the other modes --dry-run
	// cannot be used with.
	if msg == "" && formatFlag != "" && (!dryRun || check) {
		switch {
		case outFormat == formatGitHub && !check:
			msg = "--format github requires --check"
		case listNames:
			msg = formatFlag + " cannot be used with --list-names"
		case showVersion && !check: // with --check, -V is reported below
			msg = formatFlag + " cannot be used with --version"
		}
	}
	if msg != "" {
		fmt.Fprintf(stderr, "made: %s\n", msg)
		return 2
	}
	if check {
		if fs.NArg() > 0 {
			fmt.Fprintln(stderr, "made: --check takes no task name")
			return 2
		}
		if f := firstSetFlag(fs, "f", "file", "env-file", "no-chdir", "check", "strict", "host", "format", "json"); f != "" {
			fmt.Fprintf(stderr, "made: --check does not take %s\n", f)
			return 2
		}
	}

	// --check, init, completion and self-update refuse --dry-run below, as any flag
	// they do not take.
	if dryRun && !check {
		for _, f := range []struct {
			set  bool
			name string
		}{{list, "-l"}, {formatFlag != "", formatFlag}, {showVersion, "-V"}, {listNames, "--list-names"}} {
			if f.set {
				fmt.Fprintf(stderr, "made: --dry-run cannot be used with %s\n", f.name)
				return 2
			}
		}
		if fs.NArg() == 0 {
			fmt.Fprintln(stderr, "made: --dry-run requires a task name")
			return 2
		}
	}

	taskTimeout, msg := resolveTimeout(fs, timeout)
	if msg != "" {
		fmt.Fprintf(stderr, "made: %s\n", msg)
		return 2
	}

	if showVersion {
		fmt.Fprintln(stdout, "made", resolveVersion())
		return 0
	}

	// An explicit empty -f (often an unset variable) must not fall back to discovery.
	fileSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "f" || f.Name == "file" {
			fileSet = true
		}
	})
	if fileSet && file == "" {
		fmt.Fprintln(stderr, "made: -f requires a file path")
		return 2
	}

	// init is reserved: it scaffolds even when a task named "init" exists, and needs no
	// task file, like --version.
	if fs.NArg() > 0 && fs.Arg(0) == "init" {
		if file != "" {
			fmt.Fprintf(stderr, "made: init does not take -f; it creates %s in the current directory\n", discover.Names[0])
			return 2
		}
		if f := firstSetFlag(fs, "f", "file"); f != "" {
			fmt.Fprintf(stderr, "made: init does not take %s\n", f)
			return 2
		}
		return runInit(fs.Args()[1:], stdout, stderr)
	}

	// completion is reserved like init: it prints a script and needs no task file.
	if fs.NArg() > 0 && fs.Arg(0) == "completion" {
		if file != "" {
			fmt.Fprintln(stderr, "made: completion does not take -f")
			return 2
		}
		if f := firstSetFlag(fs, "f", "file"); f != "" {
			fmt.Fprintf(stderr, "made: completion does not take %s\n", f)
			return 2
		}
		var script []byte
		ok := fs.NArg() == 2
		if ok {
			script, ok = completion.Script(fs.Arg(1))
		}
		if !ok {
			fmt.Fprintf(stderr, "made: completion takes one of: %s\n", strings.Join(completion.Shells, ", "))
			return 2
		}
		_, _ = stdout.Write(script)
		return 0
	}

	// self-update is reserved like init: it replaces the made binary and needs no task file.
	if fs.NArg() > 0 && fs.Arg(0) == "self-update" {
		if file != "" {
			fmt.Fprintln(stderr, "made: self-update does not take -f")
			return 2
		}
		if f := firstSetFlag(fs, "f", "file"); f != "" {
			fmt.Fprintf(stderr, "made: self-update does not take %s\n", f)
			if dryRun { // self-update's own --dry-run goes after it
				fmt.Fprintln(stderr, "made: hint: did you mean made self-update --dry-run?")
			}
			return 2
		}
		return selfUpdate(fs.Args()[1:], stdout, stderr)
	}

	// --format describes made's own output, not a task's.
	if formatFlag != "" && !check && !list && fs.NArg() > 0 {
		fmt.Fprintf(stderr, "made: %s cannot be used when running a task (use -l to list the tasks)\n", formatFlag)
		return 2
	}

	res, err := discover.Resolve(file)
	for _, s := range res.Skipped {
		fmt.Fprintf(stderr, "made: skipping %s: %s\n", display.Escape(s.Path), display.EscapeErr(s.Err))
	}
	if err != nil {
		fmt.Fprintf(stderr, "made: %s\n", display.EscapeErr(err))
		if ue := (*discover.UntrustedError)(nil); errors.As(err, &ue) {
			fmt.Fprintf(stderr, "made: hint: if you trust it, make it yours and not writable by others (chmod go-w), or run it deliberately with made -f %s\n", display.ShellQuotePath(ue.Path))
		}
		return 1
	}
	if len(res.Others) > 0 && !listNames {
		fmt.Fprintf(stderr, "made: using %s (also found %s)\n", display.Escape(res.Path), strings.Join(res.Others, ", "))
	}
	file = res.Path

	if check {
		return runCheck(stdout, stderr, file, res.Explicit, res.Trusted, strict, lint.Options{Host: host}, outFormat)
	}

	// Tab completion runs --list-names with the typed -f value, so a pipe there must
	// fail at once rather than block or read the terminal.
	source, regular, err := discover.Read(file, res.Explicit && !listNames, res.Trusted)
	if err != nil {
		fmt.Fprintf(stderr, "made: cannot read %s: %s\n", display.Path(file), display.EscapeErr(pathOnlyOnce(file, err)))
		return 1
	}

	type parsed struct {
		tasks []task.Task
		err   error
	}
	out, err := withinParseTimeout(func() parsed {
		tasks, perr := parser.Parse(source)
		return parsed{tasks, perr}
	})
	if err == nil {
		err = out.err
	}
	tasks := out.tasks
	if nest := (*parser.NestingError)(nil); errors.As(err, &nest) {
		fmt.Fprintf(stderr, "made: cannot parse %s: line %d: %s\n", display.Escape(file), nest.Line, display.EscapeErr(err))
		fmt.Fprintf(stderr, "made: hint: flatten the lists or blockquotes on that line or indent it less (lines in code blocks count too); run made --check -f %s\n", display.ShellQuotePath(file))
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "made: cannot parse %s: %s\n", display.Escape(file), display.EscapeErr(err))
		return 1
	}

	if listNames {
		printNames(stdout, tasks)
		return 0
	}

	// Every command that must stay quiet (completion, scripts, init, --check, -V,
	// self-update) has returned by now. The notice comes from the cache and is printed
	// after the task, so it is never mixed with the task's output or waited for.
	notice := startUpdateCheck(stdout, stderr)
	defer func() {
		if line := notice.Notice(); line != "" {
			fmt.Fprintln(stderr, line)
		}
	}()

	runTask := !list && fs.NArg() > 0
	// Before runnableTasks, so its warnings cite lines of a file already named.
	if runTask && res.FromParent && len(res.Others) == 0 { // the duplicate note already named it
		fmt.Fprintf(stderr, "made: using %s\n", display.Escape(file))
	}
	tasks = runnableTasks(stderr, tasks)

	if !runTask {
		if outFormat == formatJSON {
			writeTasksJSON(stdout, file, tasks)
			if len(tasks) == 0 {
				fmt.Fprintf(stderr, "made: no tasks found in %s\n", display.Escape(file))
			}
			return 0
		}
		printTasks(stdout, stderr, file, tasks)
		return 0
	}

	name := fs.Arg(0)
	task, ok := find(tasks, name)
	if !ok {
		fmt.Fprintf(stderr, "made: unknown task %q\n", name)
		printSuggestion(stderr, tasks, name)
		fmt.Fprintln(stderr)
		printTasks(stdout, stderr, file, tasks)
		return 1
	}

	// A pipe or device has no directory of its own (it would be /dev or /dev/fd), so
	// its tasks run in the current directory.
	dir := ""
	if !noChdir && regular {
		abs, err := filepath.Abs(file)
		if err != nil {
			fmt.Fprintf(stderr, "made: %s\n", display.EscapeErr(err))
			return 1
		}
		dir = filepath.Dir(abs)
	}

	// Everything after the task name goes to the script. Flag parsing already stopped
	// at the task name, so a leading "--" is optional; drop one if present.
	taskArgs := fs.Args()[1:]
	if len(taskArgs) > 0 && taskArgs[0] == "--" {
		taskArgs = taskArgs[1:]
	}

	env, ok := envFile.load(stderr)
	if !ok {
		return 1
	}

	if dryRun {
		// runner.Run builds its process from the same Prepare, so this is what runs.
		cmd, err := runner.Prepare(task, dir, taskArgs)
		if err != nil {
			return reportRunError(stderr, err)
		}
		return printDryRun(stdout, stderr, file, task, cmd, env)
	}

	ctx, force, stop, received := notifySignal(taskTimeout, taskSignals()...)
	runErr := runner.Run(ctx, force, task, dir, taskArgs, env.vars...)
	stop() // from here on, a signal or the timeout can no longer be recorded in ctx
	return taskStatus(ctx, stderr, task.Name, runErr, received())
}

// taskStatus returns made's exit code for the task called name, given ctx, the context it
// ran with, runErr, what runner.Run returned, and received, the signal that cancelled ctx
// (nil if none did). Only runErr tells whether the signal or the timeout counts: either
// may have been recorded after Run had already seen the task exit.
func taskStatus(ctx context.Context, stderr io.Writer, name string, runErr error, received os.Signal) int {
	// A task that handled Ctrl-C or Ctrl-\ itself and exited reports its own status, as
	// when run from a shell. Otherwise made was interrupted like a shell would be: 128+n
	// for the signal it received, whatever status the torn-down task ended with.
	var handled *runner.SignalHandledError
	if errors.As(runErr, &handled) {
		runErr = handled.Err
	} else if errors.Is(runErr, context.Canceled) {
		if sig, ok := received.(syscall.Signal); ok {
			return 128 + int(sig)
		}
		if after, ok := timedOut(ctx); ok {
			fmt.Fprintf(stderr, "made: task %q timed out after %v\n", name, after)
			return exitTimedOut
		}
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return taskExitCode(exitErr)
		}
		return reportRunError(stderr, runErr)
	}
	return 0
}

// reportRunError prints an error runner.Run or runner.Prepare returned for a task that
// did not start and returns made's exit code for it: 127 or 126 for an interpreter that
// is missing or cannot be executed, 126 for arguments too large to start, otherwise 1.
func reportRunError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "made: %s\n", display.EscapeErr(err))
	var interpErr *runner.InterpreterError
	var argErr *runner.ArgLimitError
	switch {
	case errors.As(err, &interpErr):
		return interpErr.ExitCode()
	case errors.As(err, &argErr):
		return argErr.ExitCode()
	}
	return 1
}

// printDryRun prints, for made --dry-run, what running t from file would execute: the
// file and the task's line, the working directory (the current one when c.Dir is
// empty), the interpreter, the names of the variables in the --env-file file, its argv
// one element per line with the script shown as <script>, and then the script argument
// itself. Everything is escaped for the terminal (see display.Escape); the script keeps
// its newlines and tabs.
func printDryRun(stdout, stderr io.Writer, file string, t task.Task, c runner.Command, env taskEnv) int {
	if abs, err := filepath.Abs(file); err == nil {
		file = abs
	}
	dir := c.Dir
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(stderr, "made: %s\n", display.EscapeErr(err))
			return 1
		}
		dir = wd
	}
	var b strings.Builder
	fmt.Fprintf(&b, "file:        %s:%d\n", display.Path(file), t.Line)
	fmt.Fprintf(&b, "task:        %s\n", display.Path(t.Name))
	fmt.Fprintf(&b, "dir:         %s\n", display.Path(dir))
	fmt.Fprintf(&b, "interpreter: %s\n", display.Path(c.Path))
	env.printNames(&b)
	b.WriteString("argv:\n")
	for i, a := range c.Args {
		s := display.Path(a)
		if i == c.ScriptIndex {
			s = "<script>"
		}
		fmt.Fprintf(&b, "  %s\n", s)
	}
	b.WriteString("script:\n")
	script := display.EscapeScript(c.Args[c.ScriptIndex])
	b.WriteString(script)
	if !strings.HasSuffix(script, "\n") {
		b.WriteString("\n")
	}
	_, _ = io.WriteString(stdout, b.String())
	return 0
}

// find returns the task called name, normalized like the parser normalizes headings
// so a name typed as written in the Madefile matches.
func find(tasks []task.Task, name string) (task.Task, bool) {
	name = parser.NormalizeSpace(name)
	for _, t := range tasks {
		if t.Name == name {
			return t, true
		}
	}
	return task.Task{}, false
}

// runnableTasks drops the tasks that cannot be run by name, reporting each on
// stderr: one with an empty name, and one whose name an earlier task already has
// (find returns the first).
func runnableTasks(stderr io.Writer, tasks []task.Task) []task.Task {
	defined := map[string]int{} // task name -> line of its first definition
	kept := tasks[:0:0]
	for _, t := range tasks {
		if t.Name == "" {
			fmt.Fprintf(stderr, "made: task at line %d has an empty name; it is skipped\n", t.Line)
			continue
		}
		if first, ok := defined[t.Name]; ok {
			fmt.Fprintf(stderr, "made: task %q is defined again at line %d; only the first (line %d) runs\n", t.Name, t.Line, first)
			continue
		}
		defined[t.Name] = t.Line
		kept = append(kept, t)
	}
	return kept
}

// pathOnlyOnce returns the reason inside err when it is a *fs.PathError for path, so
// a message that already names path does not repeat it, otherwise err.
func pathOnlyOnce(path string, err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Path == path {
		return pathErr.Err
	}
	return err
}

func printTasks(stdout, stderr io.Writer, file string, tasks []task.Task) {
	if len(tasks) == 0 {
		fmt.Fprintf(stderr, "made: no tasks found in %s\n", display.Escape(file))
		return
	}
	fmt.Fprintf(stdout, "Tasks in %s:\n", display.Escape(file))
	names := make([]string, len(tasks))
	widths := make([]int, len(tasks))
	maxW := 0
	for i, t := range tasks {
		names[i] = display.Sanitize(t.Name)
		widths[i] = display.Width(names[i])
		maxW = max(maxW, widths[i])
	}
	for i, t := range tasks {
		desc := display.Sanitize(strings.ReplaceAll(t.Description, "\n", " "))
		fmt.Fprintf(stdout, "  %s%s%s\n", names[i], strings.Repeat(" ", maxW-widths[i]+2), desc)
	}
}

// printNames writes one task per line as "name<TAB>description" for the completion
// scripts, with no header. The description is flattened to one line. Tasks whose
// name is empty once sanitized are left out: they cannot be completed, and bash's
// read would take the description of a "\tdesc" line as the name.
func printNames(stdout io.Writer, tasks []task.Task) {
	for _, t := range tasks {
		name := display.Sanitize(t.Name)
		if name == "" {
			continue
		}
		desc := display.Sanitize(strings.ReplaceAll(t.Description, "\n", " "))
		fmt.Fprintf(stdout, "%s\t%s\n", name, desc)
	}
}
