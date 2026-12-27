package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/Tarektouati/made/internal/discover"
	"github.com/Tarektouati/made/internal/display"
	"github.com/Tarektouati/made/internal/lint"
)

// runCheck lints the task file at path for made --check, prints the findings to
// stdout in format, and returns the exit code: 1 if there is an error (or, with
// strict, a warning), otherwise 0. A file that cannot be read is reported on stderr
// as text in every format, exit 1. explicit and trusted are as for discover.Read;
// opts selects the optional checks.
func runCheck(stdout, stderr io.Writer, path string, explicit bool, trusted fs.FileInfo, strict bool, opts lint.Options, format outputFormat) int {
	var diags []lint.Diagnostic
	source, _, err := discover.Read(path, explicit, trusted)
	switch {
	case errors.Is(err, discover.ErrTooLarge):
		diags = []lint.Diagnostic{{Severity: lint.Error, Rule: "file-too-large",
			Msg: fmt.Sprintf("file exceeds the maximum size of %d bytes", discover.MaxBytes)}}
	case err != nil:
		fmt.Fprintf(stderr, "made: cannot read %s: %s\n", display.Path(path), display.EscapeErr(pathOnlyOnce(path, err)))
		return 1
	default:
		diags, err = withinParseTimeout(func() []lint.Diagnostic { return lint.Check(source, opts) })
		if err != nil {
			diags = []lint.Diagnostic{{Severity: lint.Error, Rule: "parse-timeout", Msg: err.Error()}}
		}
	}
	var errs, warns int
	switch format {
	case formatJSON:
		errs, warns = writeDiagnosticsJSON(stdout, path, diags)
	case formatGitHub:
		errs, warns = writeDiagnosticsGitHub(stdout, path, diags)
	default:
		errs, warns = printDiagnostics(stdout, path, diags)
	}
	if errs > 0 || (strict && warns > 0) {
		return 1
	}
	return 0
}

// printDiagnostics writes one "path:line: severity: rule: message" line per finding
// (without ":line" for a whole-file finding) and a summary, and returns the error and
// warning counts. It prints nothing when diags is empty.
func printDiagnostics(w io.Writer, path string, diags []lint.Diagnostic) (errs, warns int) {
	if len(diags) == 0 {
		return 0, 0
	}
	path = display.Escape(path)
	for _, d := range diags {
		loc := path
		if d.Line > 0 {
			loc = fmt.Sprintf("%s:%d", path, d.Line)
		}
		fmt.Fprintf(w, "%s: %s: %s: %s\n", loc, d.Severity, d.Rule, display.Sanitize(d.Msg))
	}
	return writeSummary(w, diags)
}

// plural formats n with noun, adding "s" unless n is 1.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
