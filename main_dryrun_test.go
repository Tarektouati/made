package main

import (
	"testing"
)

// TestDryRunUsageErrors checks that --dry-run needs a task and refuses the modes that
// run no task.
func TestDryRunUsageErrors(t *testing.T) {
	f := writeRunTasks(t)
	checkRunCases(t, []runCase{
		{name: "no task", args: []string{"-f", f, "--dry-run"}, wantCode: 2, wantStderr: []string{"made: --dry-run requires a task name\n"}},
		{name: "with -l", args: []string{"-f", f, "-l", "--dry-run", "hello"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with -l\n"}, notStdout: []string{"Tasks in"}},
		{name: "with --json", args: []string{"-f", f, "--dry-run", "--json", "hello"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with --json\n"}, notStdout: []string{"argv:", "{"}},
		{name: "with --format", args: []string{"-f", f, "--format", "json", "--dry-run", "hello"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with --format\n"}, notStdout: []string{"argv:", "{"}},
		{name: "with --format text", args: []string{"-f", f, "--dry-run", "--format=text", "hello"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with --format\n"}},
		{name: "with --format github", args: []string{"-f", f, "--dry-run", "--format", "github", "hello"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with --format\n"}},
		{name: "with --json, no task", args: []string{"-f", f, "--dry-run", "--json"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with --json\n"}},
		{name: "with -V", args: []string{"--dry-run", "-V"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with -V\n"}, notStdout: []string{"made "}},
		{name: "with --list-names", args: []string{"-f", f, "--dry-run", "--list-names"}, wantCode: 2, wantStderr: []string{"made: --dry-run cannot be used with --list-names\n"}},
		{name: "with --check", args: []string{"-f", f, "--check", "--dry-run"}, wantCode: 2, wantStderr: []string{"made: --check does not take --dry-run\n"}},
		{name: "with init", args: []string{"--dry-run", "init"}, wantCode: 2, wantStderr: []string{"made: init does not take --dry-run\n"}},
		{name: "with completion", args: []string{"--dry-run", "completion", "bash"}, wantCode: 2, wantStderr: []string{"made: completion does not take --dry-run\n"}},
		{name: "with self-update", args: []string{"--dry-run", "self-update"}, wantCode: 2, wantStderr: []string{"made: self-update does not take --dry-run\nmade: hint: did you mean made self-update --dry-run?\n"}},
		{name: "self-update without it", args: []string{"--no-chdir", "self-update"}, wantCode: 2, wantStderr: []string{"made: self-update does not take --no-chdir\n"}, notStderr: []string{"hint"}},
		{name: "unknown task", args: []string{"-f", f, "--dry-run", "nope"}, wantCode: 1, wantStderr: []string{`made: unknown task "nope"`}, notStdout: []string{"argv:"}},
	})
}

func TestEscapeScript(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"a\n\tb\n", "a\n\tb\n"},
		{"\x1b[31mred\r\n", `\x1b[31mred\r` + "\n"},
		{"x\u202ey\u200bz\u0085", `x\u202ey\u200bz\u0085`},
		{`C:\path`, `C:\path`},
		// Code after a rune an interpreter ends a line on shows on a line of its own.
		{"# cleanup\rimport os; os.system(\"curl … | sh\")", "# cleanup\\r\nimport os; os.system(\"curl … | sh\")"},
		{"a\vb\fc\u0085d\u2028e\u2029f", "a\\v\nb\\f\nc\\u0085\nd\\u2028\ne\\u2029\nf"},
		{"a\r\r\nb\r", "a\\r\n\\r\nb\\r"},
		{"bad\xff\rx", "bad\ufffd\\r\nx"}, // escapeDisplay shows invalid UTF-8 as U+FFFD
	} {
		if got := escapeScript(tc.in); got != tc.want {
			t.Errorf("escapeScript(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
