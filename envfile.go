package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Tarektouati/made/internal/discover"
	"github.com/Tarektouati/made/internal/display"
	"github.com/Tarektouati/made/internal/envfile"
)

// envFileFlag is the value of --env-file. It counts how often the flag was given, so a
// second file is refused rather than silently replacing the first.
type envFileFlag struct {
	path  string
	count int
}

func (f *envFileFlag) String() string { return f.path }

func (f *envFileFlag) Set(path string) error {
	f.path = path
	f.count++
	return nil
}

// usageError returns what is wrong with how the flag was given, or "".
func (f *envFileFlag) usageError() string {
	switch {
	case f.count > 1:
		return "--env-file can be given only once"
	case f.count == 1 && f.path == "": // often an unset shell variable
		return "--env-file requires a file path"
	}
	return ""
}

// taskEnv is what --env-file adds to a task's environment.
type taskEnv struct {
	path  string   // the env file; empty without --env-file
	vars  []string // the NAME=value entries to add, for runner.Run
	names []string // every name in the file, for made --dry-run, which never shows a value
	set   map[string]bool
}

// load reads the env file, leaving out the variables made's environment already has,
// even with an empty value. made's own environment is not changed. A file that cannot be
// read or parsed is reported on stderr, without its contents, and ok is false.
func (f *envFileFlag) load(stderr io.Writer) (env taskEnv, ok bool) {
	if f.count == 0 {
		return taskEnv{}, true
	}
	source, _, err := discover.Read(f.path, true, nil)
	if err != nil {
		fmt.Fprintf(stderr, "made: cannot read %s: %s\n", display.Path(f.path), display.EscapeErr(pathOnlyOnce(f.path, err)))
		return taskEnv{}, false
	}
	vars, err := envfile.Parse(source)
	if err != nil {
		fmt.Fprintf(stderr, "made: cannot parse %s: %s\n", display.Path(f.path), display.EscapeErr(err))
		return taskEnv{}, false
	}
	env = taskEnv{path: f.path, set: map[string]bool{}}
	for _, v := range vars {
		env.names = append(env.names, v.Name)
		if _, set := os.LookupEnv(v.Name); set {
			env.set[v.Name] = true
		} else {
			env.vars = append(env.vars, v.Name+"="+v.Value)
		}
	}
	return env, true
}

// printNames writes the env file and its variables' names, or (none), for made --dry-run.
// It prints nothing without --env-file.
func (e taskEnv) printNames(w io.Writer) {
	if e.path == "" {
		return
	}
	path := e.path
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	fmt.Fprintf(w, "env-file:    %s\n", display.Path(path))
	if len(e.names) == 0 {
		fmt.Fprintln(w, "env:         (none)")
		return
	}
	fmt.Fprintln(w, "env:")
	for _, name := range e.names {
		if e.set[name] {
			name += " (already set, not loaded)"
		}
		fmt.Fprintf(w, "  %s\n", name)
	}
}
