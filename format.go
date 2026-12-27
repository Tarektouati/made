package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tarektouati/made/internal/display"
	"github.com/Tarektouati/made/internal/lint"
	"github.com/Tarektouati/made/internal/task"
)

// outputFormat is the value of --format: how made -l and made --check print.
type outputFormat string

const (
	formatText   outputFormat = "text"
	formatJSON   outputFormat = "json"
	formatGitHub outputFormat = "github"
)

// outputFormats lists the --format values, in the order the usage text names them.
var outputFormats = []outputFormat{formatText, formatJSON, formatGitHub}

// parseFormat returns the outputFormat named s, or false if there is none.
func parseFormat(s string) (outputFormat, bool) {
	for _, f := range outputFormats {
		if string(f) == s {
			return f, true
		}
	}
	return "", false
}

// formatNames returns the --format values joined with sep.
func formatNames(sep string) string {
	names := make([]string, len(outputFormats))
	for i, f := range outputFormats {
		names[i] = string(f)
	}
	return strings.Join(names, sep)
}

// jsonSchemaVersion is the "version" field of made's JSON output. Within a version,
// fields may be added but are never removed or renamed; see docs/cli.md.
const jsonSchemaVersion = 1

// taskJSON is one task in made -l --json.
type taskJSON struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Language    string `json:"language"`
	Line        int    `json:"line"`
}

// listJSON is the output of made -l --json.
type listJSON struct {
	Version int        `json:"version"`
	File    string     `json:"file"`
	Tasks   []taskJSON `json:"tasks"`
}

// diagnosticJSON is one finding in made --check --format json. Line 0 means the
// finding concerns the whole file.
type diagnosticJSON struct {
	Line     int    `json:"line"`
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
}

// checkJSON is the output of made --check --format json.
type checkJSON struct {
	Version     int              `json:"version"`
	File        string           `json:"file"`
	Errors      int              `json:"errors"`
	Warnings    int              `json:"warnings"`
	Diagnostics []diagnosticJSON `json:"diagnostics"`
}

// writeJSON writes v as one line of JSON. Strings are written as parsed, not
// sanitized for a terminal: encoding/json escapes control characters, and HTML
// characters are left alone.
func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // only the writer can fail, as with fmt.Fprintf elsewhere
}

// writeTasksJSON writes tasks, read from file, as made -l --json.
func writeTasksJSON(w io.Writer, file string, tasks []task.Task) {
	out := listJSON{Version: jsonSchemaVersion, File: file, Tasks: make([]taskJSON, 0, len(tasks))}
	for _, t := range tasks {
		out.Tasks = append(out.Tasks, taskJSON{Name: t.Name, Description: t.Description, Language: t.Lang, Line: t.Line})
	}
	writeJSON(w, out)
}

// countDiagnostics returns the number of errors and of warnings in diags.
func countDiagnostics(diags []lint.Diagnostic) (errs, warns int) {
	for _, d := range diags {
		if d.Severity == lint.Warning {
			warns++
		} else {
			errs++
		}
	}
	return errs, warns
}

// writeSummary writes the line that ends the text and github formats, such as
// "2 problems (1 error, 1 warning)", and returns the error and warning counts.
func writeSummary(w io.Writer, diags []lint.Diagnostic) (errs, warns int) {
	errs, warns = countDiagnostics(diags)
	fmt.Fprintf(w, "%s (%s, %s)\n", plural(len(diags), "problem"), plural(errs, "error"), plural(warns, "warning"))
	return errs, warns
}

// writeDiagnosticsJSON writes diags for the file at path as made --check --format
// json, even when there are none, and returns the error and warning counts.
func writeDiagnosticsJSON(w io.Writer, path string, diags []lint.Diagnostic) (errs, warns int) {
	errs, warns = countDiagnostics(diags)
	out := checkJSON{Version: jsonSchemaVersion, File: path, Errors: errs, Warnings: warns,
		Diagnostics: make([]diagnosticJSON, 0, len(diags))}
	for _, d := range diags {
		out.Diagnostics = append(out.Diagnostics, diagnosticJSON{Line: d.Line, Severity: d.Severity.String(), Rule: d.Rule, Message: d.Msg})
	}
	writeJSON(w, out)
	return errs, warns
}

// writeDiagnosticsGitHub writes one GitHub Actions workflow command per finding
// (::error or ::warning, with file, line and title properties) and the summary line
// of the text format, and returns the error and warning counts. It prints nothing
// when diags is empty.
func writeDiagnosticsGitHub(w io.Writer, path string, diags []lint.Diagnostic) (errs, warns int) {
	if len(diags) == 0 {
		return 0, 0
	}
	file := escapeGitHubProperty(githubPath(path))
	for _, d := range diags {
		props := "file=" + file
		if d.Line > 0 {
			props += fmt.Sprintf(",line=%d", d.Line)
		}
		props += ",title=" + escapeGitHubProperty("made: "+d.Rule)
		fmt.Fprintf(w, "::%s %s::%s\n", githubCommand(d.Severity), props, escapeGitHubData(display.Sanitize(d.Msg)))
	}
	return writeSummary(w, diags)
}

// githubCommand returns the workflow command that annotates a finding of severity
// sev: error and warning map to their own commands, and any other level lint may
// add later to notice, the mildest annotation, rather than being shown as an error.
func githubCommand(sev lint.Severity) string {
	switch sev {
	case lint.Error:
		return "error"
	case lint.Warning:
		return "warning"
	default:
		return "notice"
	}
}

// escapeGitHubData escapes s for the message of a workflow command, as the Actions
// toolkit does, so it cannot end the command or start another one.
func escapeGitHubData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

// escapeGitHubProperty escapes s for a property value of a workflow command, which
// additionally may not contain the ':' and ',' that separate the properties.
func escapeGitHubProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

// githubPath returns path relative to $GITHUB_WORKSPACE, with slashes, when the file
// is inside the workspace, so annotations attach to the file even when made runs in
// a subdirectory. Otherwise, or when the variable is unset, it returns path as is.
func githubPath(path string) string {
	ws := os.Getenv("GITHUB_WORKSPACE")
	if ws == "" {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if rel, ok := relInside(ws, abs); ok {
		return rel
	}
	// The workspace or the file may be reached through a symlink; compare real paths.
	realWS, err1 := filepath.EvalSymlinks(ws)
	realAbs, err2 := filepath.EvalSymlinks(abs)
	if err1 == nil && err2 == nil {
		if rel, ok := relInside(realWS, realAbs); ok {
			return rel
		}
	}
	return path
}

// relInside returns target relative to base, with slashes, if target is inside base.
func relInside(base, target string) (string, bool) {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// resolveFormat returns the output format chosen by --format and --json, the flag
// that chose it as typed in messages ("--json" or "--format", "" when neither was
// given), and a usage error message, empty if the flags are valid.
func resolveFormat(fs *flag.FlagSet, format string, jsonOut bool) (outputFormat, string, string) {
	formatSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "format" {
			formatSet = true
		}
	})
	switch {
	case formatSet && jsonOut && format != string(formatJSON):
		return "", "", "--json cannot be combined with --format " + display.Escape(format)
	case jsonOut:
		return formatJSON, "--json", ""
	case !formatSet:
		return formatText, "", ""
	}
	f, ok := parseFormat(format)
	if !ok {
		return "", "", "--format takes one of: " + formatNames(", ")
	}
	return f, "--format", ""
}
