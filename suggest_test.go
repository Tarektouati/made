package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Tarektouati/made/internal/task"
)

// TestRunSuggestsCloseTasks pins the whole stderr of an unknown task: the hint sits
// between the error and the blank line before the list, which stays on stdout.
func TestRunSuggestsCloseTasks(t *testing.T) {
	var src strings.Builder
	for _, name := range []string{"build", "test", "test-pkg", "run all", "cat", "bar", "bit", "init", "self-update", `say "hi"`} {
		src.WriteString("### " + name + "\n```bash\nexit 0\n```\n")
	}
	f := writeTemp(t, "Madefile.md", src.String())
	for _, tc := range []struct {
		name  string
		typed string
		error string // the unknown-task line
		hint  string // empty for none
	}{
		{"one", "biuld", `made: unknown task "biuld"`, `made: hint: did you mean "build"?`},
		{"two", "tes", `made: unknown task "tes"`, `made: hint: did you mean "test" or "test-pkg"?`},
		{"three", "bat", `made: unknown task "bat"`, `made: hint: did you mean "cat", "bar" or "bit"?`},
		{"case", "BUILD", `made: unknown task "BUILD"`, `made: hint: did you mean "build"?`},
		{"spaces are normalized as for lookup", "  run \t al ", `made: unknown task "  run \t al "`, `made: hint: did you mean "run all"?`},
		{"quotes in the name", `say "ho"`, `made: unknown task "say \"ho\""`, `made: hint: did you mean "say \"hi\""?`},
		{"none", "deploy", `made: unknown task "deploy"`, ""},
		{"empty", "", `made: unknown task ""`, ""},
		{"reserved", "inti", `made: unknown task "inti"`, ""},
		{"reserved prefix", "self-up", `made: unknown task "self-up"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.error + "\n"
			if tc.hint != "" {
				want += tc.hint + "\n"
			}
			want += "\n"
			for _, args := range [][]string{{"-f", f, tc.typed}, {"-f", f, "--dry-run", tc.typed}} {
				var stdout, stderr bytes.Buffer
				if code := run(args, &stdout, &stderr); code != 1 {
					t.Errorf("run(%q) = %d, want 1", args, code)
				}
				if stderr.String() != want {
					t.Errorf("run(%q) stderr = %q, want %q", args, &stderr, want)
				}
				if !strings.HasPrefix(stdout.String(), "Tasks in "+f+":\n") {
					t.Errorf("run(%q) stdout = %q, want the task list", args, &stdout)
				}
			}
		})
	}
}

func TestRunSuggestsDuplicateOnce(t *testing.T) {
	f := writeTemp(t, "Madefile.md", dupTasksMD)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-f", f, "dpu"}, &stdout, &stderr); code != 1 {
		t.Errorf("run = %d, want 1", code)
	}
	if want := dupWarning + "made: unknown task \"dpu\"\nmade: hint: did you mean \"dup\"?\n\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", &stderr, want)
	}
}

// TestPrintSuggestionEscapes uses a name the parser would have cleaned, to check that
// the hint does not rely on it.
func TestPrintSuggestionEscapes(t *testing.T) {
	var stderr bytes.Buffer
	printSuggestion(&stderr, []task.Task{{Name: "build\x1b[2J\u200b"}}, "build")
	if want := `made: hint: did you mean "build\x1b[2J\u200b"?` + "\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", &stderr, want)
	}
}
