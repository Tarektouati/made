package skill

import (
	"regexp"
	"strings"
	"testing"
)

// frontmatter splits a rendered skill into its frontmatter lines and its body. It
// fails the test unless the file opens with "---" and the frontmatter closes.
func frontmatter(t *testing.T, s string) (lines []string, body string) {
	t.Helper()
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		t.Fatalf("skill does not start with a --- line:\n%.200s", s)
	}
	fm, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatal("skill frontmatter has no closing --- line")
	}
	return strings.Split(fm, "\n"), body
}

// TestSourceHasOnePlaceholder checks the embedded file has exactly one version
// placeholder, so Render always fills metadata.version and nothing else.
func TestSourceHasOnePlaceholder(t *testing.T) {
	if n := strings.Count(source, placeholder); n != 1 {
		t.Fatalf("SKILL.md has %d %s placeholders, want 1", n, placeholder)
	}
}

// TestSourceIsLF checks that .gitattributes keeps SKILL.md LF on every checkout,
// including git on Windows with core.autocrlf, which CI's Windows job uses.
func TestSourceIsLF(t *testing.T) {
	if strings.Contains(source, "\r") {
		t.Error("SKILL.md was checked out with CR line endings; .gitattributes must keep it eol=lf")
	}
}

// TestRenderNormalisesCRLF checks that a SKILL.md embedded with CRLF line endings
// still renders the same skill, with LF.
func TestRenderNormalisesCRLF(t *testing.T) {
	lf := source
	if strings.Contains(lf, "\r") {
		lf = strings.ReplaceAll(lf, "\r\n", "\n")
	}
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	want := string(render(lf, "v1.2.3"))
	for name, src := range map[string]string{"LF": lf, "CRLF": crlf} {
		got := string(render(src, "v1.2.3"))
		if got != want {
			t.Errorf("%s source: rendered skill differs from the LF one", name)
		}
		if strings.Contains(got, "\r") {
			t.Errorf("%s source: rendered skill holds a CR", name)
		}
		if !strings.HasPrefix(got, "---\nname: made\n") || !strings.Contains(got, "\nmetadata:\n  version: \"v1.2.3\"\n---\n") {
			t.Errorf("%s source: rendered frontmatter is wrong:\n%.400q", name, got)
		}
	}
}

// TestRenderFrontmatter checks the fields agents and skill loaders read: a valid
// name, a description within the limits of the Agent Skills format, and the version.
func TestRenderFrontmatter(t *testing.T) {
	for _, version := range []string{"v1.2.3", "dev", "v0.0.0-20260101000000-abcdef123456+dirty"} {
		t.Run(version, func(t *testing.T) {
			s := string(Render(version))
			if strings.Contains(s, placeholder) {
				t.Errorf("rendered skill still holds %s", placeholder)
			}
			lines, body := frontmatter(t, s)
			fields := map[string]string{}
			for i, line := range lines {
				key, value, ok := strings.Cut(line, ":")
				if !ok {
					t.Fatalf("frontmatter line %d %q is not key: value", i+1, line)
				}
				fields[key] = strings.TrimSpace(value)
			}

			if name := fields["name"]; name != "made" {
				t.Errorf("name = %q, want made", name)
			}
			if !regexp.MustCompile(`^[a-z0-9-]{1,64}$`).MatchString(fields["name"]) {
				t.Errorf("name %q is not 1-64 lowercase letters, digits or hyphens", fields["name"])
			}

			desc := fields["description"]
			unquoted, hasOpen := strings.CutPrefix(desc, `"`)
			unquoted, hasClose := strings.CutSuffix(unquoted, `"`)
			if !hasOpen || !hasClose || strings.ContainsAny(unquoted, `"\`) {
				t.Errorf("description %q is not a plain double-quoted string", desc)
			}
			if unquoted == "" || len(unquoted) > 1024 {
				t.Errorf("description is %d bytes, want 1-1024", len(unquoted))
			}
			if strings.ContainsAny(unquoted, "<>") {
				t.Errorf("description %q holds < or >, which skill loaders reject", unquoted)
			}

			if _, ok := fields["metadata"]; !ok || fields["metadata"] != "" {
				t.Errorf("frontmatter has no metadata: map (got %q)", fields["metadata"])
			}
			if got, want := fields["  version"], `"`+version+`"`; got != want {
				t.Errorf("metadata.version = %s, want %s", got, want)
			}

			if !strings.HasPrefix(body, "\n# made\n") {
				t.Errorf("body does not start with the # made heading:\n%.100s", body)
			}
		})
	}
}
