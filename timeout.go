package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os/exec"
	"time"
)

// exitTimedOut is made's exit code when --timeout ended the task, as for timeout(1).
const exitTimedOut = 124

// taskTimedOut is the cancellation cause of a watchSignals context when the task ran
// longer than after. It has no Signal method, so runner.Run does not take it for a
// Ctrl-C the task has already received, and asks the task to stop at once.
type taskTimedOut struct{ after time.Duration }

func (e taskTimedOut) Error() string { return fmt.Sprintf("timed out after %v", e.after) }

// timedOut reports whether the timeout is what ended the task, and how long it was. ctx
// is runner.Run's context and runErr what it returned. A task that could not start gives
// another error than those below, which is then what made must report.
func timedOut(ctx context.Context, runErr error) (time.Duration, bool) {
	var e taskTimedOut
	if !errors.As(context.Cause(ctx), &e) {
		return 0, false
	}
	// context.Canceled is a task that handled SIGTERM and exited 0, or one the timeout
	// stopped before its process was started.
	var exitErr *exec.ExitError
	return e.after, runErr == nil || errors.Is(runErr, context.Canceled) || errors.As(runErr, &exitErr)
}

// resolveTimeout returns the duration given with --timeout, 0 when the flag was not
// given, and a usage error message, empty if the flags are valid. An empty or zero value
// (often an unset variable) is an error rather than no limit. --timeout needs a task, so
// the modes that run none are refused.
func resolveTimeout(fs *flag.FlagSet, value string) (time.Duration, string) {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "timeout" {
			set = true
		}
	})
	if !set {
		return 0, ""
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Sprintf("invalid --timeout %q: want a positive duration such as 30s, 5m or 1h30m", value)
	}
	for _, m := range []struct{ flag, name string }{{"list", "-l"}, {"version", "-V"}, {"list-names", "--list-names"}} {
		if fs.Lookup(m.flag).Value.String() == "true" {
			return 0, "--timeout cannot be used with " + m.name
		}
	}
	if fs.NArg() == 0 {
		return 0, "--timeout requires a task name"
	}
	return d, ""
}
