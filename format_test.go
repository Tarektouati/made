package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Tarektouati/made/internal/lint"
	"github.com/Tarektouati/made/internal/task"
)

func TestEscapeGitHub(t *testing.T) {
	for _, tt := range []struct{ in, data, prop string }{
		{"plain", "plain", "plain"},
		{"100%", "100%25", "100%25"},
		{"%0A", "%250A", "%250A"}, // a literal escape is not decoded by the runner
		{"a\nb", "a%0Ab", "a%0Ab"},
		{"a\r\nb", "a%0D%0Ab", "a%0D%0Ab"},
		{"a: b", "a: b", "a%3A b"},
		{"a,b", "a,b", "a%2Cb"},
		{"x\n::error::y", "x%0A::error::y", "x%0A%3A%3Aerror%3A%3Ay"},
		{"%:,\r\n", "%25:,%0D%0A", "%25%3A%2C%0D%0A"},
	} {
		if got := escapeGitHubData(tt.in); got != tt.data {
			t.Errorf("escapeGitHubData(%q) = %q, want %q", tt.in, got, tt.data)
		}
		if got := escapeGitHubProperty(tt.in); got != tt.prop {
			t.Errorf("escapeGitHubProperty(%q) = %q, want %q", tt.in, got, tt.prop)
		}
	}
}

func TestGitHubCommand(t *testing.T) {
	for _, tt := range []struct {
		sev  lint.Severity
		want string
	}{
		{lint.Error, "error"},
		{lint.Warning, "warning"},
		{lint.Warning + 1, "notice"}, // a level lint does not have yet
	} {
		if got := githubCommand(tt.sev); got != tt.want {
			t.Errorf("githubCommand(%d) = %q, want %q", tt.sev, got, tt.want)
		}
	}
}

func TestGitHubPath(t *testing.T) {
	ws := t.TempDir()
	sub := filepath.Join(ws, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(sub, "Madefile.md")
	if err := os.WriteFile(inside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "Madefile.md")

	t.Setenv("GITHUB_WORKSPACE", "")
	if got := githubPath(inside); got != inside {
		t.Errorf("unset workspace: githubPath = %q, want %q", got, inside)
	}

	t.Setenv("GITHUB_WORKSPACE", ws)
	for _, tt := range []struct{ in, want string }{
		{inside, "sub/Madefile.md"},
		{outside, outside},
		{ws, ws}, // the workspace itself is not a file in it
	} {
		if got := githubPath(tt.in); got != tt.want {
			t.Errorf("githubPath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	// A relative path is taken from the current directory.
	t.Chdir(sub)
	if got := githubPath("Madefile.md"); got != "sub/Madefile.md" {
		t.Errorf("relative: githubPath = %q, want %q", got, "sub/Madefile.md")
	}

	// A workspace reached through a symlink still matches the real path.
	if runtime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "ws")
		if err := os.Symlink(ws, link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GITHUB_WORKSPACE", link)
		if got := githubPath(inside); got != "sub/Madefile.md" {
			t.Errorf("symlinked workspace: githubPath = %q, want %q", got, "sub/Madefile.md")
		}
	}
}

func TestWriteTasksJSON(t *testing.T) {
	var b bytes.Buffer
	writeTasksJSON(&b, "dir/Madefile.md", []task.Task{
		{Name: "build <&>", Description: "Line one.\nLine two.", Lang: "bash", Script: "echo secret", Line: 3},
		{Name: "bell\a", Lang: "python", Line: 9},
	})
	out := b.String()
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Errorf("output is not one line: %q", out)
	}
	for _, s := range []string{`"build <&>"`, `"bell\u0007"`, `"Line one.\nLine two."`} {
		if !strings.Contains(out, s) {
			t.Errorf("output %s lacks %s", out, s)
		}
	}
	if strings.Contains(out, "secret") || strings.Contains(out, `"script"`) {
		t.Errorf("output %s includes the script", out)
	}
	var got map[string]any
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"version": 1.0,
		"file":    "dir/Madefile.md",
		"tasks": []any{
			map[string]any{"name": "build <&>", "description": "Line one.\nLine two.", "language": "bash", "line": 3.0},
			map[string]any{"name": "bell\a", "description": "", "language": "python", "line": 9.0},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}

	b.Reset()
	writeTasksJSON(&b, "m.md", nil)
	if want := `{"version":1,"file":"m.md","tasks":[]}` + "\n"; b.String() != want {
		t.Errorf("no tasks: got %q, want %q", &b, want)
	}
}

func TestWriteSummary(t *testing.T) {
	e := lint.Diagnostic{Severity: lint.Error}
	w := lint.Diagnostic{Severity: lint.Warning}
	for _, tt := range []struct {
		diags       []lint.Diagnostic
		want        string
		errs, warns int
	}{
		{[]lint.Diagnostic{e}, "1 problem (1 error, 0 warnings)\n", 1, 0},
		{[]lint.Diagnostic{w}, "1 problem (0 errors, 1 warning)\n", 0, 1},
		{[]lint.Diagnostic{e, w, w}, "3 problems (1 error, 2 warnings)\n", 1, 2},
	} {
		var b bytes.Buffer
		errs, warns := writeSummary(&b, tt.diags)
		if b.String() != tt.want || errs != tt.errs || warns != tt.warns {
			t.Errorf("writeSummary = %q, %d, %d; want %q, %d, %d", &b, errs, warns, tt.want, tt.errs, tt.warns)
		}
	}
}

func TestWriteDiagnosticsJSON(t *testing.T) {
	var b bytes.Buffer
	errs, warns := writeDiagnosticsJSON(&b, "m.md", []lint.Diagnostic{
		{Severity: lint.Error, Rule: "file-too-large", Msg: "too big"},
		{Line: 4, Severity: lint.Warning, Rule: "docs-fence", Msg: `task "a" <b>`},
	})
	if errs != 1 || warns != 1 {
		t.Errorf("counts = %d, %d, want 1, 1", errs, warns)
	}
	want := `{"version":1,"file":"m.md","errors":1,"warnings":1,"diagnostics":[` +
		`{"line":0,"severity":"error","rule":"file-too-large","message":"too big"},` +
		`{"line":4,"severity":"warning","rule":"docs-fence","message":"task \"a\" <b>"}]}` + "\n"
	if b.String() != want {
		t.Errorf("got  %s\nwant %s", &b, want)
	}

	b.Reset()
	writeDiagnosticsJSON(&b, "m.md", nil)
	if want := `{"version":1,"file":"m.md","errors":0,"warnings":0,"diagnostics":[]}` + "\n"; b.String() != want {
		t.Errorf("clean: got %q, want %q", &b, want)
	}
}

func TestWriteDiagnosticsGitHub(t *testing.T) {
	t.Setenv("GITHUB_WORKSPACE", "")
	var b bytes.Buffer
	errs, warns := writeDiagnosticsGitHub(&b, "a,b:c%.md", []lint.Diagnostic{
		{Severity: lint.Error, Rule: "file-too-large", Msg: "too big"},
		{Line: 7, Severity: lint.Warning, Rule: "extra-code-block", Msg: "100% ignored:\nnext\x1b[31m"},
	})
	if errs != 1 || warns != 1 {
		t.Errorf("counts = %d, %d, want 1, 1", errs, warns)
	}
	// display.Sanitize drops the newline and ESC before escaping, so the message stays
	// on one line and cannot start another workflow command.
	want := "::error file=a%2Cb%3Ac%25.md,title=made%3A file-too-large::too big\n" +
		"::warning file=a%2Cb%3Ac%25.md,line=7,title=made%3A extra-code-block::100%25 ignored:next[31m\n" +
		"2 problems (1 error, 1 warning)\n"
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", &b, want)
	}

	b.Reset()
	if errs, warns := writeDiagnosticsGitHub(&b, "m.md", nil); errs != 0 || warns != 0 || b.Len() != 0 {
		t.Errorf("clean: counts %d, %d, output %q, want nothing", errs, warns, &b)
	}
}
