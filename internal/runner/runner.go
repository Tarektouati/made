// Package runner executes a parsed task's script.
package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tarektouati/made/internal/task"
)

// killGrace is how long a cancelled task is given to exit on SIGTERM before whatever is
// left of it is force-killed with SIGKILL.
const killGrace = 3 * time.Second

// survivorPoll is how often a cancelled task is checked for members that outlived the
// interpreter during the grace period.
const survivorPoll = 50 * time.Millisecond

// teardown records how a running task is torn down on cancellation: as a process group
// when it has one, otherwise through pids, the interpreter's descendants recorded during
// teardown so the same set can be force-killed after they are orphaned. sig is
// the signal that cancelled the task, if known.
type teardown struct {
	grouped bool
	pids    []int
	sig     os.Signal
}

// record adds the pids not recorded yet to td.
func (td *teardown) record(pids []int) {
	for _, pid := range pids {
		if !slices.Contains(td.pids, pid) {
			td.pids = append(td.pids, pid)
		}
	}
}

// runningInterpreters holds the pids of the interpreters Run has started and not yet
// returned from, so they are not taken for orphans of a task (see orphans), which on
// Linux are made's children too.
var (
	runningMu           sync.Mutex
	runningInterpreters = map[int]bool{}
)

// setInterpreter records pid as a running interpreter, or forgets it.
func setInterpreter(pid int, on bool) {
	runningMu.Lock()
	defer runningMu.Unlock()
	if on {
		runningInterpreters[pid] = true
	} else {
		delete(runningInterpreters, pid)
	}
}

// isInterpreter reports whether pid is an interpreter Run is running.
func isInterpreter(pid int) bool {
	runningMu.Lock()
	defer runningMu.Unlock()
	return runningInterpreters[pid]
}

// SignalHandledError is returned by Run when the task, cancelled by a signal the
// terminal sent to all its processes (Ctrl-C, Ctrl-\), exited by itself within the
// grace period instead of being torn down. Err is the task's own result (nil when it
// exited 0), which the caller can report as a shell would.
type SignalHandledError struct {
	Err error
}

func (e *SignalHandledError) Error() string {
	if e.Err == nil {
		return "task exited on its own after the signal"
	}
	return e.Err.Error()
}

func (e *SignalHandledError) Unwrap() error { return e.Err }

// cancelSignal returns the signal that cancelled ctx, or nil. It is found through the
// context's cause: an error in its chain with a Signal() os.Signal method.
func cancelSignal(ctx context.Context) os.Signal {
	var s interface{ Signal() os.Signal }
	if errors.As(context.Cause(ctx), &s) {
		return s.Signal()
	}
	return nil
}

// interpreter is the program that runs a script passed as a single inline argument.
type interpreter struct {
	cmd  string   // executable to run
	opts []string // options passed before flag (e.g. strict-mode shell options)
	flag string   // flag that precedes the inline script (e.g. -c, -e)
	// argSep is always inserted between the script and the task arguments: "made" for
	// shells (it becomes $0, so the first argument is $1, with or without arguments), and
	// "--" for interpreters that keep parsing options after the script (fish, node, ruby,
	// perl) and would otherwise take dash-prefixed arguments as their own options. python
	// needs none: -c ends its option parsing.
	argSep []string
	// noPad disables the leading space inlineScript adds to a script starting with "-"
	// or "+", for interpreters where leading whitespace is significant (python).
	noPad bool
}

// Strict-mode options for shell interpreters, so a multi-line task stops at the first
// failing command instead of reporting only the last command's status. They are passed
// as interpreter options rather than prepended to the script, which keeps the script's
// line numbers intact. A script can opt out with `set +e` / `set +o pipefail`.
var (
	// strictPipefail is errexit plus pipefail, for shells that support pipefail.
	strictPipefail = []string{"-e", "-o", "pipefail"}
	// strictPOSIX is errexit only: pipefail is not portable across sh implementations
	// (e.g. older dash).
	strictPOSIX = []string{"-e"}
)

// Argument separators (see interpreter.argSep).
var (
	shellSep  = []string{"made"}
	endOfOpts = []string{"--"}
)

// interpreters maps a fenced code block's language to its interpreter. The language
// is matched case-insensitively; the empty language defaults to bash so a plain
// fence keeps working. fish has no errexit option (a fish task continues past
// failures) and non-shell interpreters fail on an uncaught error, so only bash, sh,
// and zsh get strict-mode options.
var interpreters = map[string]interpreter{
	"":           {"bash", strictPipefail, "-c", shellSep, false},
	"bash":       {"bash", strictPipefail, "-c", shellSep, false},
	"sh":         {"sh", strictPOSIX, "-c", shellSep, false},
	"shell":      {"bash", strictPipefail, "-c", shellSep, false},
	"zsh":        {"zsh", strictPipefail, "-c", shellSep, false},
	"fish":       {"fish", nil, "-c", endOfOpts, false},
	"python":     {"python3", nil, "-c", nil, true},
	"python3":    {"python3", nil, "-c", nil, true},
	"node":       {"node", nil, "-e", endOfOpts, false},
	"js":         {"node", nil, "-e", endOfOpts, false},
	"javascript": {"node", nil, "-e", endOfOpts, false},
	"ruby":       {"ruby", nil, "-e", endOfOpts, false},
	"perl":       {"perl", nil, "-e", endOfOpts, false},
}

// fallbacks lists interpreters tried in order when a language's interpreter is not on
// PATH. Only the "python" fence falls back; "python3" stays explicit. The fallback
// python may be Python 2 on older systems; a python3 fence never runs it.
var fallbacks = map[string][]string{"python": {"python"}}

// Run executes the task's script with the interpreter chosen by the code-fence
// language (defaulting to bash for a plain fence), inheriting the current process's
// stdin/stdout/stderr and environment. The script runs in dir; an empty dir inherits
// the current process's working directory. An unsupported language
// returns an error before anything runs. The interpreter is looked up in the absolute
// PATH entries only (see lookInterpreter). An interpreter that cannot be started returns
// an *InterpreterError naming it, the task, and its language; it wraps exec.ErrNotFound
// when the interpreter is not on PATH and fs.ErrPermission when a file of that name is
// on PATH but not executable. The python fence falls back to python when python3 is
// not on PATH. A task the OS refuses to start because the script, or its arguments and
// environment, are too large returns an *ArgLimitError giving their sizes, before
// anything runs. A failing script returns an *exec.ExitError whose
// ExitCode the caller can propagate.
//
// Shell tasks run in strict mode: bash and zsh with errexit and pipefail, sh with
// errexit only. A failing command therefore stops the task with its exit code rather
// than being masked by a later successful one. A script that wants the shell's lenient
// defaults opts out itself with `set +e` (and `set +o pipefail`).
//
// Any args are passed to the script as positional parameters: $1, "$@" in shells,
// $argv in fish, sys.argv[1:] in python, process.argv.slice(1) in node, ARGV in ruby,
// and @ARGV in perl.
//
// Any env entries ("NAME=value") are added to the task's environment, except those whose
// name the current process already has set, even to an empty value. They do not affect
// the interpreter lookup, which uses the current process's PATH.
//
// Cancelling ctx (e.g. on SIGINT) tears down the whole task, not just the interpreter,
// so spawned grandchildren are not orphaned: the task's process group, or when stdin is
// a terminal (and the task shares made's group) the interpreter and its descendants, is
// sent SIGTERM, and whatever outlives the grace period is sent SIGKILL. When the
// cancelling signal (see cancelSignal) may have come from the terminal on stdin, which
// sends SIGINT and SIGQUIT to its whole foreground group, nothing is signaled during a
// first grace period, so the task's processes handle Ctrl-C as if they had been run
// directly; whatever is still running after it is torn down as above. A task that exits
// by itself then returns a *SignalHandledError wrapping its result. The error of any
// other task stopped by the cancel matches context.Canceled, as well as the task's own
// *exec.ExitError if it has one. A cancel after Run has seen the task exit changes
// nothing, so only these errors, not ctx, tell whether the cancel counted.
// Closing force during the grace period sends SIGKILL right away instead of waiting
// killGrace; a nil force never fires.
//
// An empty or blank script (see EmptyScript) returns an error before anything runs,
// as does one containing a NUL byte, which cannot be passed as an argument. On Linux
// the interpreter is also killed if made itself dies.
func Run(ctx context.Context, force <-chan struct{}, t task.Task, dir string, args []string, env ...string) error {
	c, err := Prepare(t, dir, args)
	if err != nil {
		return err
	}
	// An absolute path is not looked up again, so exec.ErrDot cannot occur. It is also
	// argv[0]: given a bare name, bash ($BASH) and python (sys.executable) search PATH
	// themselves and can find the relative-entry binary made skipped.
	cmd := exec.CommandContext(ctx, c.Path, c.Args[1:]...)
	cmd.Dir = c.Dir
	if len(env) > 0 {
		// os/exec keeps the last of duplicate names, so an inherited variable wins.
		// cmd.Environ, unlike os.Environ, has PWD set to cmd.Dir, which os/exec no longer
		// adds once cmd.Env is set.
		cmd.Env = slices.Concat(env, cmd.Environ())
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	// We tear down the process group ourselves on cancellation; neutralize os/exec's
	// built-in kill, which would target only the interpreter and orphan its children.
	cmd.Cancel = func() error { return nil }
	td := &teardown{grouped: configureProcessGroup(cmd)}
	setParentDeathSignal(cmd)

	if err := cmd.Start(); err != nil {
		if argListTooLong(err) {
			e := &ArgLimitError{Task: t.Name, Interp: filepath.Base(cmd.Path), ScriptLen: ScriptLen(t.Lang, t.Script),
				ArgCount: len(args), EnvLen: envLen(cmd.Environ()), Err: err, lim: hostLimits()}
			for _, a := range args {
				e.ArgsLen += argLen(a)
			}
			e.Script = e.lim.blamesScript(e.ScriptLen, e.ArgsLen, e.EnvLen)
			return e
		}
		return startError(err, cmd, c.Name, c.cands, t)
	}

	setInterpreter(cmd.Process.Pid, true)
	defer setInterpreter(cmd.Process.Pid, false)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	return await(ctx, cmd, td, done, force)
}

// await returns the started task's result, read from done, or tears the task down once
// ctx is cancelled. When both have happened the cancel counts, whichever select picks.
// done must be buffered: a result read too early is put back for the teardown.
func await(ctx context.Context, cmd *exec.Cmd, td *teardown, done chan error, force <-chan struct{}) error {
	select {
	case err := <-done:
		if ctx.Err() == nil {
			return err
		}
		done <- err
	case <-ctx.Done():
	}
	td.sig = cancelSignal(ctx)
	var err error
	if fromTerminal(td) {
		err = awaitTerminalSignal(cmd, td, done, force)
	} else {
		err = tearDown(cmd, td, done, force)
	}
	var handled *SignalHandledError
	if errors.As(err, &handled) {
		return err
	}
	return errors.Join(context.Canceled, err)
}

// Command is what Run executes for a task: the interpreter found on PATH and the exact
// argument vector it is started with. Run builds its process from a Command and from
// nothing else, so printing one (made --dry-run) shows what a run would execute.
type Command struct {
	Name string // the interpreter candidate found, e.g. "bash" or the "python" fallback
	Path string // its absolute path
	// Args is the full argument vector, Args[0] == Path: the interpreter's options, its
	// inline-script flag, the script (Args[ScriptIndex], with the pad inlineScript may
	// add), the argument separator and the task's arguments.
	Args        []string
	ScriptIndex int
	Dir         string   // working directory; empty inherits the current one
	cands       []string // the candidates looked up, for Run's start errors
}

// Prepare resolves what Run would execute for t in dir with args, without running
// anything. It returns the errors Run returns before starting a process: an
// unsupported language, an empty script or one with a NUL byte, and an
// *InterpreterError for an interpreter that is not on PATH or not executable. Errors
// the OS only reports when the process starts, such as an *ArgLimitError or a broken
// #! line, cannot be predicted.
func Prepare(t task.Task, dir string, args []string) (Command, error) {
	lang := NormalizeLang(t.Lang)
	in, ok := interpreters[lang]
	if !ok {
		return Command{}, unsupportedError(t)
	}
	if EmptyScript(t.Script) {
		return Command{}, fmt.Errorf("task %q has an empty code block; nothing to run", t.Name)
	}
	if i := strings.IndexByte(t.Script, 0); i >= 0 {
		return Command{}, fmt.Errorf("task %q: script contains a NUL byte (line %d of the script)", t.Name, strings.Count(t.Script[:i], "\n")+1)
	}
	cands := append([]string{in.cmd}, fallbacks[lang]...)
	name, path, ok := lookInterpreter(cands)
	if !ok {
		return Command{}, notFoundError(cands, t)
	}
	argv := append([]string{path}, in.opts...)
	argv = append(argv, in.flag)
	scriptIndex := len(argv)
	argv = append(argv, inlineScript(in, t.Script))
	argv = append(argv, in.argSep...)
	argv = append(argv, args...)
	return Command{Name: name, Path: path, Args: argv, ScriptIndex: scriptIndex, Dir: dir, cands: cands}, nil
}

// tearDown stops a cancelled task: SIGTERM, then SIGKILL for whatever outlives the
// grace period or right away once force is closed. It returns the interpreter's result.
func tearDown(cmd *exec.Cmd, td *teardown, done <-chan error, force <-chan struct{}) error {
	signalTerm(cmd, td)
	deadline := time.After(killGrace)
	select {
	case err := <-done:
		// Leader exited on SIGTERM; the rest of the task keeps the remainder of the
		// grace period before any survivor is force-killed.
		awaitSurvivors(cmd, td, deadline, force)
		signalKill(cmd, td)
		return err
	case <-force:
		signalKill(cmd, td)
		return <-done
	case <-deadline:
		signalKill(cmd, td)
		return <-done
	}
}

// awaitTerminalSignal handles a cancel by a signal the terminal already sent to every
// process of the task (see fromTerminal): nothing is sent during the grace period, so
// the task handles it as if run directly, while its descendants are recorded. A task
// still running after the grace period is torn down; one whose interpreter exited
// returns a *SignalHandledError, once its surviving descendants are gone or, after the
// grace period, have been sent SIGTERM and, after another one, SIGKILL.
func awaitTerminalSignal(cmd *exec.Cmd, td *teardown, done <-chan error, force <-chan struct{}) error {
	deadline := time.After(killGrace)
	for {
		trackDescendants(cmd, td)
		select {
		case err := <-done:
			awaitSurvivors(cmd, td, deadline, force)
			if survivors(cmd, td) {
				signalTermSurvivors(cmd, td)
				awaitSurvivors(cmd, td, time.After(killGrace), force)
				signalKill(cmd, td)
			}
			// os/exec reports context.Canceled for a cancelled process that exited 0.
			if errors.Is(err, context.Canceled) {
				err = nil
			}
			return &SignalHandledError{Err: err}
		case <-force:
			trackDescendants(cmd, td)
			signalKill(cmd, td)
			return <-done
		case <-deadline:
			return tearDown(cmd, td, done, force)
		case <-time.After(survivorPoll):
		}
	}
}

// awaitSurvivors returns once no member of the cancelled task outlives its interpreter,
// or when deadline fires or force is closed. Meanwhile it keeps recording the processes
// the survivors start (see trackSurvivors).
func awaitSurvivors(cmd *exec.Cmd, td *teardown, deadline <-chan time.Time, force <-chan struct{}) {
	for trackSurvivors(cmd, td); survivors(cmd, td); trackSurvivors(cmd, td) {
		select {
		case <-deadline:
			return
		case <-force:
			return
		case <-time.After(survivorPoll):
		}
	}
}

// inlineScript returns the script as passed after the interpreter's inline flag. A
// script starting with "-" or "+" gets a leading space so the interpreter doesn't parse
// it as an option (shells read both as option prefixes), unless in.noPad is set.
func inlineScript(in interpreter, script string) string {
	if !in.noPad && (strings.HasPrefix(script, "-") || strings.HasPrefix(script, "+")) {
		return " " + script
	}
	return script
}

// unsupportedError is the error for a task whose fence language Run does not accept.
func unsupportedError(t task.Task) error {
	return fmt.Errorf("unsupported language %q; supported: %s", t.Lang, supportedLanguages())
}

// supportedLanguages returns the named languages, sorted, for error messages; the
// empty default is omitted.
func supportedLanguages() string {
	return strings.Join(Languages(), ", ")
}

// NormalizeLang folds a fence language the way Run and Supported match it: trimmed
// and lowercased.
func NormalizeLang(lang string) string {
	return strings.ToLower(strings.TrimSpace(lang))
}

// Supported reports whether Run accepts a fence language. Matching ignores case and
// surrounding whitespace; the empty language is supported (it runs with bash).
func Supported(lang string) bool {
	_, ok := interpreters[NormalizeLang(lang)]
	return ok
}

// Languages returns the supported fence languages, sorted, without the empty default.
func Languages() []string {
	keys := make([]string, 0, len(interpreters))
	for k := range interpreters {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// langLabel describes a fence language for error messages, naming the bash default
// when the fence has no language.
func langLabel(lang string) string {
	if l := strings.TrimSpace(lang); l != "" {
		return fmt.Sprintf("%q", l)
	}
	return `"bash" (default for a plain fence)`
}

// InterpreterError reports that a task's interpreter could not be started.
type InterpreterError struct {
	Cmd       string   // interpreter name, e.g. "python3"
	Fallbacks []string // interpreters also tried when Cmd was not on PATH (in PATH's absolute entries)
	Path      string   // resolved or found path; empty when nothing was found
	Task      string
	Lang      string // raw fence language
	Err       error  // exec.ErrNotFound, fs.ErrPermission, or the start errno
	// NotExecutable is set when a file named Cmd is on PATH without execute
	// permission. A start errno such as EACCES (e.g. a noexec mount) also matches
	// fs.ErrPermission but leaves this false.
	NotExecutable bool
}

func (e *InterpreterError) Error() string {
	req := fmt.Sprintf("required by task %q, language %s", e.Task, langLabel(e.Lang))
	switch {
	case errors.Is(e.Err, exec.ErrNotFound):
		if len(e.Fallbacks) > 0 {
			names := make([]string, 0, 1+len(e.Fallbacks))
			for _, n := range append([]string{e.Cmd}, e.Fallbacks...) {
				names = append(names, fmt.Sprintf("%q", n))
			}
			return fmt.Sprintf("neither %s was found on PATH (%s); install one or change the code fence language",
				strings.Join(names, " nor "), req)
		}
		return fmt.Sprintf("%q was not found on PATH (%s); install it or change the code fence language", e.Cmd, req)
	case e.NotExecutable:
		return fmt.Sprintf("%q at %s is not executable (%s); make it executable or fix PATH", e.Cmd, e.Path, req)
	case errors.Is(e.Err, fs.ErrNotExist):
		return fmt.Sprintf("cannot run %q at %s (%s): %v; check its #! line", e.Cmd, e.Path, req, e.Err)
	default:
		return fmt.Sprintf("cannot run %q at %s (%s): %v", e.Cmd, e.Path, req, e.Err)
	}
}

func (e *InterpreterError) Unwrap() error { return e.Err }

// ExitCode follows the shell convention: 127 when the interpreter is not found, 126
// when it is found but cannot be executed.
func (e *InterpreterError) ExitCode() int {
	if errors.Is(e.Err, exec.ErrNotFound) {
		return 127
	}
	return 126
}

// ArgLimitError is the error Run returns when the OS refuses to start a task because
// what it passes is too large: the script itself when Script is set, otherwise the
// task's arguments together with, on Unix, the environment. Run blames the script when
// it alone reaches the OS's cap on one argument (on Windows, the command line) or,
// where the OS caps only the total, when it is larger than the arguments and
// environment together. It holds sizes only, never argument or environment contents.
type ArgLimitError struct {
	Task      string
	Interp    string // base name of the interpreter, e.g. "bash"
	Script    bool   // the script is what the OS rejects
	ScriptLen int    // see ScriptLen, in ArgUnit
	ArgCount  int    // number of task arguments
	ArgsLen   int    // total size of the task arguments, in ArgUnit
	EnvLen    int    // size of the environment in bytes, counted on Unix only
	Err       error  // the OS error
	lim       osLimits
}

func (e *ArgLimitError) Error() string {
	l := e.lim
	if l.os == "" {
		l = hostLimits()
	}
	if e.Script {
		return fmt.Sprintf("task %q: script is %d %s, %s; move the bulk of it into a file the task runs: %v",
			e.Task, e.ScriptLen, l.unit, l.scriptDetail(e.Interp, e.ScriptLen), e.Err)
	}
	args := fmt.Sprintf("%d arguments totalling %d %s", e.ArgCount, e.ArgsLen, l.unit)
	if e.ArgCount == 1 {
		args = fmt.Sprintf("1 argument of %d %s", e.ArgsLen, l.unit)
	}
	return fmt.Sprintf("task %q: %s: %v", e.Task, l.argsDetail(e, args), e.Err)
}

// osLimits describes how an OS limits what exec passes to a new process; hostLimits
// returns the running OS's.
type osLimits struct {
	os      string // name for messages: "Linux", "macOS", "Windows", or "the OS"
	unit    string // unit sizes are counted in, as ArgUnit
	perArg  int    // size from which a single argument or environment string is rejected; 0 if none
	total   int    // approximate limit on arguments plus environment together; 0 if not known
	cmdLine bool   // perArg is the whole command line, which excludes the environment
}

// blamesScript reports whether a script of scriptLen is what the OS rejected, given the
// arguments and environment passed with it: it reaches the cap on one argument or, with
// only a total cap, is more than the rest together, so moving it into a file fixes most.
func (l osLimits) blamesScript(scriptLen, argsLen, envLen int) bool {
	if l.perArg > 0 {
		return scriptLen >= l.perArg
	}
	return scriptLen > argsLen+envLen
}

// scriptDetail says why a script of scriptLen that blamesScript is too large for interp.
func (l osLimits) scriptDetail(interp string, scriptLen int) string {
	switch {
	case l.cmdLine:
		return fmt.Sprintf("too large to pass to %q on the command line (%s limits the whole command line to %d %s)", interp, l.os, l.perArg, l.unit)
	case l.perArg > 0:
		return fmt.Sprintf("too large to pass to %q as a command-line argument (%s rejects a single argument of %d %s or more)", interp, l.os, l.perArg, l.unit)
	case l.total > 0 && scriptLen >= l.total:
		return fmt.Sprintf("too large to pass to %q as a command-line argument (%s limits arguments plus environment to about %d %s in total)", interp, l.os, l.total, l.unit)
	case l.total > 0:
		return fmt.Sprintf("most of the arguments plus environment passed to %q, which %s limits to about %d %s in total", interp, l.os, l.total, l.unit)
	default:
		return fmt.Sprintf("most of the arguments plus environment passed to %q, which %s limits in total", interp, l.os)
	}
}

// argsDetail says why e, whose script is not to blame, is too large; args describes
// the task arguments.
func (l osLimits) argsDetail(e *ArgLimitError, args string) string {
	if l.cmdLine {
		return fmt.Sprintf("the command line is too long to start %q (script %d %s, %s); %s limits it to %d %s",
			e.Interp, e.ScriptLen, l.unit, args, l.os, l.perArg, l.unit)
	}
	var limit string
	switch {
	case l.perArg > 0 && l.total > 0:
		limit = fmt.Sprintf("%s limits their total to about %d %s and rejects any single one of %d %s or more", l.os, l.total, l.unit, l.perArg, l.unit)
	case l.perArg > 0:
		limit = fmt.Sprintf("%s limits their total size and rejects any single one of %d %s or more", l.os, l.perArg, l.unit)
	case l.total > 0:
		limit = fmt.Sprintf("%s limits their total to about %d %s", l.os, l.total, l.unit)
	default:
		limit = fmt.Sprintf("%s limits their total size", l.os)
	}
	return fmt.Sprintf("arguments plus environment are too large to start %q (script %d %s, %s, environment about %d bytes); %s",
		e.Interp, e.ScriptLen, l.unit, args, e.EnvLen, limit)
}

func (e *ArgLimitError) Unwrap() error { return e.Err }

// ExitCode is 126, as a shell exits when exec refuses a command it found.
func (e *ArgLimitError) ExitCode() int { return 126 }

// lookInterpreter returns the first of cands found in an absolute PATH directory, and
// its path. Relative entries (".", "", "bin") are skipped, so a binary found through
// one never runs; on Windows the current directory is not searched either.
func lookInterpreter(cands []string) (name, path string, ok bool) {
	for _, c := range cands {
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(dir) {
				continue
			}
			if p, err := exec.LookPath(filepath.Join(dir, c)); err == nil {
				return c, p, true
			}
		}
	}
	return "", "", false
}

// Resolve reports whether the task's interpreter can be found on PATH the way Run
// looks for it (in the absolute entries only), without running anything. It returns
// nil when it is found, the error Run would return when the interpreter is missing or
// not executable (an *InterpreterError), or an unsupported-language error. An
// interpreter that is found can still fail to start, e.g. through a broken #! line.
func Resolve(t task.Task) error {
	lang := NormalizeLang(t.Lang)
	in, ok := interpreters[lang]
	if !ok {
		return unsupportedError(t)
	}
	cands := append([]string{in.cmd}, fallbacks[lang]...)
	if _, _, ok := lookInterpreter(cands); !ok {
		return notFoundError(cands, t)
	}
	return nil
}

// ScriptLen returns the size of a script in the fence language lang once passed to its
// interpreter, in ArgUnit as the OS counts it against ArgLimit: it includes the pad
// added to a script starting with "-" or "+". An unsupported language gets no pad.
func ScriptLen(lang, script string) int {
	if in, ok := interpreters[NormalizeLang(lang)]; ok {
		script = inlineScript(in, script)
	}
	return argLen(script)
}

// ScriptTooLarge reports whether ScriptLen is at least ArgLimit, so Run cannot start
// the script on Windows or on Linux with 4 KiB pages; larger pages and macOS accept
// more. It is false for an unsupported language.
func ScriptTooLarge(lang, script string) bool {
	return Supported(lang) && ScriptLen(lang, script) >= ArgLimit
}

// EmptyScript reports whether script has nothing but whitespace, so Run refuses it.
func EmptyScript(script string) bool {
	return strings.TrimSpace(script) == ""
}

// startError turns a cmd.Start failure into an *InterpreterError when the interpreter
// was missing, not executable, or could not be executed; other errors pass through.
// name is the candidate cmd runs, which the error names.
func startError(err error, cmd *exec.Cmd, name string, cands []string, t task.Task) error {
	if errors.Is(err, exec.ErrNotFound) {
		return notFoundError(cands, t)
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Op == "fork/exec" {
		return &InterpreterError{Cmd: name, Path: cmd.Path, Task: t.Name, Lang: t.Lang, Err: pathErr.Err}
	}
	return err
}

// notFoundError returns the *InterpreterError for none of cands being on PATH: a
// not-executable one when a file named after a candidate is on PATH anyway.
func notFoundError(cands []string, t task.Task) *InterpreterError {
	for _, c := range cands {
		if p := findNonExecutable(c); p != "" {
			return &InterpreterError{Cmd: c, Path: p, Task: t.Name, Lang: t.Lang, Err: fs.ErrPermission, NotExecutable: true}
		}
	}
	return &InterpreterError{Cmd: cands[0], Fallbacks: cands[1:], Task: t.Name, Lang: t.Lang, Err: exec.ErrNotFound}
}

// findNonExecutable returns the first regular file named name in an absolute PATH
// directory, or "" if there is none. exec.LookPath skips such files when they are not
// executable.
func findNonExecutable(name string) string {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}
