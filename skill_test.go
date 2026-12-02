package main

import (
	"bytes"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestSkillFlag checks that --skill prints the skill anywhere, with no task file, and
// stands alone.
func TestSkillFlag(t *testing.T) {
	t.Chdir(t.TempDir()) // no Madefile here or above it up to the temp root
	f := writeRunTasks(t)
	checkRunCases(t, []runCase{
		{name: "--skill", args: []string{"--skill"}, wantStdout: []string{"---\nname: made\n", "\nmetadata:\n  version: ", "# made"}, notStderr: []string{"made"}},
		{name: "single dash", args: []string{"-skill"}, wantStdout: []string{"name: made"}},
		{name: "help wins", args: []string{"--skill", "-h"}, wantStdout: []string{"Usage: made", "--skill"}, notStdout: []string{"name: made"}},
		{name: "task name", args: []string{"--skill", "hello"}, wantCode: 2, wantStderr: []string{"made: --skill takes no arguments\n"}, notStdout: []string{"name: made"}},
		{name: "-l", args: []string{"--skill", "-l"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with -l\n"}, notStdout: []string{"name: made"}},
		{name: "-f", args: []string{"-f", f, "--skill"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with -f\n"}},
		{name: "--dry-run", args: []string{"--skill", "--dry-run"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with --dry-run\n"}},
		{name: "--json", args: []string{"--json", "--skill"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with --json\n"}},
		{name: "-V", args: []string{"--skill", "-V"}, wantCode: 2, wantStderr: []string{"made: --skill cannot be used with -V\n"}, notStdout: []string{"made "}},
		// After a task name, --skill is the task's argument, as any flag there is.
		{name: "task argument", args: []string{"-f", f, "-l", "hello", "--skill"}, wantStdout: []string{"hello"}, notStdout: []string{"name: made"}},
	})
}

// TestSkillVersion checks that the skill records the version made --version prints.
func TestSkillVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "0.9.0"
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--skill"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(--skill) = %d, stderr %q", code, &stderr)
	}
	if want := "\nmetadata:\n  version: \"v0.9.0\"\n"; !strings.Contains(stdout.String(), want) {
		t.Errorf("skill frontmatter lacks %q:\n%.400s", want, &stdout)
	}
}

// tokenRe matches s as a whole command-line token: --list but not --list-names,
// json but not jsonl.
func tokenRe(s string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(s) + `($|[^A-Za-z0-9_-])`)
}

// helpOutput returns what run prints for args, which must succeed.
func helpOutput(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("run(%q) = %d, stderr %q", args, code, &stderr)
	}
	return stdout.String()
}

// longFlags returns the long flags listed in a help text's Options: section, without
// --help, which every command has.
func longFlags(t *testing.T, help string) []string {
	t.Helper()
	_, opts, ok := strings.Cut(help, "Options:\n")
	if !ok {
		t.Fatalf("help has no Options: section:\n%s", help)
	}
	var flags []string
	for _, m := range regexp.MustCompile(`(?m)^ +(?:-[A-Za-z], )?(--[a-z][a-z0-9-]*)`).FindAllStringSubmatch(opts, -1) {
		if m[1] != "--help" {
			flags = append(flags, m[1])
		}
	}
	if len(flags) == 0 {
		t.Fatalf("no flags found in the Options: section:\n%s", opts)
	}
	return flags
}

// skillUnit is one paragraph, list item, table row or heading of the skill, its lines
// joined, or one line of a fenced code block. Tokens are matched within a unit, so
// re-wrapping a paragraph does not break the tests.
type skillUnit struct {
	text    string
	inFence bool // a line of a fenced code block
}

// fenceRe matches the opening line of a fenced code block, capturing its fence.
var fenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")

// skillUnits splits a Markdown skill into units.
func skillUnits(s string) []skillUnit {
	var units []skillUnit
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			units = append(units, skillUnit{text: strings.Join(cur, " ")})
			cur = nil
		}
	}
	itemRe := regexp.MustCompile(`^\s*([-*+] |\d+[.)] |\||#)`)
	fence := ""
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			// A fence closes with at least as many of the same character and nothing else.
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			} else {
				units = append(units, skillUnit{text: line, inFence: true})
			}
			continue
		}
		switch m := fenceRe.FindStringSubmatch(line); {
		case m != nil:
			flush()
			fence = m[1]
		case trimmed == "":
			flush()
		case itemRe.MatchString(line):
			flush()
			cur = []string{trimmed}
		default:
			cur = append(cur, trimmed)
		}
	}
	flush()
	return units
}

// code returns the code in a unit: all of a code block line, or the inline code
// spans of a paragraph.
func (u skillUnit) codeText() []string {
	if u.inFence {
		return []string{u.text}
	}
	var spans []string
	for _, m := range regexp.MustCompile("`+([^`]+)`+").FindAllStringSubmatch(u.text, -1) {
		spans = append(spans, m[1])
	}
	return spans
}

// subcommandsWithoutHelp are the subcommands that have no --help of their own.
var subcommandsWithoutHelp = []string{"completion"}

// TestSkillCoversHelp fails when made --help shows a flag, a subcommand, a
// subcommand's flag or a --format value that the skill does not mention, so a new one
// cannot ship without telling agents about it (issue #223), and when the skill names
// a flag or a subcommand that made does not have. The skill only needs to name each
// one; keep what it says in step with the docs by hand.
func TestSkillCoversHelp(t *testing.T) {
	units := skillUnits(helpOutput(t, "--skill"))
	// unitWith reports whether one unit of the skill holds every token.
	unitWith := func(tokens ...string) bool {
		return slices.ContainsFunc(units, func(u skillUnit) bool {
			for _, tok := range tokens {
				if !tokenRe(tok).MatchString(u.text) {
					return false
				}
			}
			return true
		})
	}
	const fix = "; document it in internal/skill/SKILL.md"

	help := helpOutput(t, "--help")
	// --skill is how the reader got the skill; every command has --help.
	known := map[string]bool{"--skill": true, "--help": true}
	for _, flag := range longFlags(t, help) {
		known[flag] = true
		if flag != "--skill" && !unitWith(flag) {
			t.Errorf("made --help lists %s, but the skill never mentions it%s", flag, fix)
		}
	}

	// Subcommands are the "made <word>" lines of the synopsis.
	usage, _, _ := strings.Cut(help, "\n\n")
	subcommands := map[string]bool{}
	for line := range strings.Lines(usage) {
		fields := strings.Fields(strings.TrimPrefix(line, "Usage:"))
		if len(fields) > 1 && fields[0] == "made" && regexp.MustCompile(`^[a-z][a-z-]*$`).MatchString(fields[1]) {
			subcommands[fields[1]] = true
		}
	}
	if len(subcommands) == 0 {
		t.Fatalf("no subcommands found in the synopsis:\n%s", usage)
	}
	for _, sub := range subcommandsWithoutHelp {
		if !subcommands[sub] {
			t.Errorf("subcommandsWithoutHelp lists %s, which made --help does not show", sub)
		}
	}
	for _, sub := range slices.Sorted(maps.Keys(subcommands)) {
		cmd := "made " + sub
		if !unitWith(cmd) {
			t.Errorf("made --help lists %q, but the skill never mentions it%s", cmd, fix)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{sub, "--help"}, &stdout, &stderr)
		if slices.Contains(subcommandsWithoutHelp, sub) {
			if code == 0 {
				t.Errorf("made %s --help succeeds; remove %s from subcommandsWithoutHelp", sub, sub)
			}
			continue
		}
		if code != 0 {
			t.Errorf("made %s --help = %d, stderr %q; want 0, or list %s in subcommandsWithoutHelp", sub, code, &stderr, sub)
			continue
		}
		// A subcommand's flags must share a unit with it: made self-update --dry-run
		// is not the task --dry-run.
		for _, flag := range longFlags(t, stdout.String()) {
			known[flag] = true
			if !unitWith(cmd, flag) {
				t.Errorf("made %s --help lists %s, but no paragraph or item of the skill names both %q and %s%s", sub, flag, cmd, flag, fix)
			}
		}
	}

	for _, f := range outputFormats {
		if !unitWith("--format", string(f)) {
			t.Errorf("--format takes %s, but no paragraph or item of the skill names both --format and %s%s", f, f, fix)
		}
	}

	// In reverse: every flag the skill names, and every "made <word>" in its code, must
	// exist. A bare -- (end of flags) is not a flag.
	flagRe := regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(--[a-z][a-z0-9-]*)`)
	cmdRe := regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])made ([a-z][a-z0-9-]*)`)
	reported := map[string]bool{}
	for _, u := range units {
		for _, m := range flagRe.FindAllStringSubmatch(u.text, -1) {
			if flag := m[1]; !known[flag] && !reported[flag] {
				reported[flag] = true
				t.Errorf("the skill names %s, which neither made --help nor a subcommand's help lists; fix internal/skill/SKILL.md", flag)
			}
		}
		for _, code := range u.codeText() {
			for _, m := range cmdRe.FindAllStringSubmatch(code, -1) {
				if sub := m[1]; !subcommands[sub] && !reported[sub] {
					reported[sub] = true
					t.Errorf("the skill shows %q, but made --help lists no such subcommand; fix internal/skill/SKILL.md", "made "+sub)
				}
			}
		}
	}
}

// failingWriter fails every write, like a full disk.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// TestSkillWriteError checks that made --skill reports a failed write and exits 1,
// so a truncated SKILL.md is not mistaken for a whole one.
func TestSkillWriteError(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"--skill"}, failingWriter{}, &stderr); code != 1 {
		t.Errorf("run(--skill) with a failing stdout = %d, want 1", code)
	}
	if got, want := stderr.String(), "made: writing skill: no space left on device\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}
