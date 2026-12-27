// Package envfile parses the variables of a .env file. It never expands anything and
// never runs anything.
package envfile

import (
	"bytes"
	"fmt"
	"strings"
)

// Var is one variable of an env file.
type Var struct{ Name, Value string }

// ParseError reports the first line Parse cannot read. It never holds anything from
// the file, which may be a secret, not even a name.
type ParseError struct {
	Line   int // 1-based
	Reason string
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Reason) }

// blank is the whitespace trimmed around names and values.
const blank = " \t\r"

// Parse returns the variables of an env file in order of first appearance; the last
// value of a name wins. Each line is empty, a # comment, or NAME=value, optionally after
// "export". Whitespace around the name and the value is dropped. A value is one of:
//
//   - unquoted: taken literally, up to a # that follows whitespace;
//   - in single quotes: taken literally;
//   - in double quotes: with the escapes \n, \r, \t, \", \\ and \$; any other backslash
//     is kept.
//
// A quoted value may span lines, and only a comment may follow it. A UTF-8 byte order
// mark is skipped, and CRLF reads as LF. Any other line is a *ParseError.
func Parse(src []byte) ([]Var, error) {
	if i := bytes.IndexByte(src, 0); i >= 0 {
		return nil, &ParseError{1 + bytes.Count(src[:i], []byte("\n")), "NUL byte"}
	}
	rest := strings.ReplaceAll(strings.TrimPrefix(string(src), "\ufeff"), "\r\n", "\n")
	var vars []Var
	index := map[string]int{} // name -> its position in vars
	for line := 1; rest != ""; line++ {
		text, after, _ := strings.Cut(rest, "\n")
		if t := strings.Trim(text, blank); t == "" || t[0] == '#' {
			rest = after
			continue
		}
		name, value, ok := strings.Cut(text, "=")
		if !ok {
			return nil, &ParseError{line, `missing "="`}
		}
		name = strings.Trim(name, blank)
		if n, found := strings.CutPrefix(name, "export"); found && n != "" && strings.ContainsRune(blank, rune(n[0])) {
			name = strings.TrimLeft(n, blank)
		}
		if !validName(name) {
			return nil, &ParseError{line, "invalid variable name (use letters, digits and _, not starting with a digit)"}
		}
		if v := strings.TrimLeft(value, blank); v != "" && (v[0] == '\'' || v[0] == '"') {
			// The value may go on past this line, so read it from rest.
			start := len(text) - len(v)
			var n int
			value, n, ok = unquote(rest[start:])
			if !ok {
				return nil, &ParseError{line, "missing closing " + v[:1]}
			}
			line += strings.Count(rest[start:start+n], "\n")
			text, after, _ = strings.Cut(rest[start+n:], "\n")
			if strings.Trim(cutComment(text), blank) != "" {
				return nil, &ParseError{line, "text after the closing quote (a comment needs a space before #)"}
			}
		} else {
			value = strings.Trim(cutComment(value), blank)
		}
		rest = after
		if i, seen := index[name]; seen {
			vars[i].Value = value
		} else {
			index[name] = len(vars)
			vars = append(vars, Var{name, value})
		}
	}
	return vars, nil
}

// unquote reads the quoted string s starts with and returns its value and its length in
// s, quotes included. ok is false when the closing quote is missing.
func unquote(s string) (value string, n int, ok bool) {
	quote := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == quote {
			return b.String(), i + 1, true
		}
		if c == '\\' && quote == '"' && i+1 < len(s) {
			if j := strings.IndexByte(`nrt"\$`, s[i+1]); j >= 0 {
				b.WriteByte("\n\r\t\"\\$"[j])
				i++
				continue
			}
		}
		b.WriteByte(c)
	}
	return "", 0, false
}

// cutComment returns s up to the first # that follows whitespace.
func cutComment(s string) string {
	for i := 1; i < len(s); i++ {
		if s[i] == '#' && strings.IndexByte(blank, s[i-1]) >= 0 {
			return s[:i]
		}
	}
	return s
}

// validName reports whether s is a name every shell accepts for a variable.
func validName(s string) bool {
	for i := range len(s) {
		c := s[i]
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return s != ""
}
