package envfile

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name, src string
		want      []Var
	}{
		{"empty file", "", nil},
		{"blank lines and comments", "\n  \t\n# A=1\n  # B=2\n", nil},
		{"plain", "A=1\nB=two words\n", []Var{{"A", "1"}, {"B", "two words"}}},
		{"no final newline", "A=1", []Var{{"A", "1"}}},
		{"whitespace trimmed", "  A \t=  1 \t\n", []Var{{"A", "1"}}},
		{"export", "export A=1\nexport\tB=2\nexport=3\n", []Var{{"A", "1"}, {"B", "2"}, {"export", "3"}}},
		{"names", "_a9=1\nlower=2\n", []Var{{"_a9", "1"}, {"lower", "2"}}},
		{"empty values", "A=\nB=''\nC=\"\"\nD= # none\n", []Var{{"A", ""}, {"B", ""}, {"C", ""}, {"D", ""}}},
		{"value with =", "A=b=c==\n", []Var{{"A", "b=c=="}}},
		{"inline comment", "A=1 # one\nB=a#b\nC=#x\nD=1\t#t\n", []Var{{"A", "1"}, {"B", "a#b"}, {"C", "#x"}, {"D", "1"}}},
		{"unquoted is literal", `A=$HOME $(id) \n it's "x"` + "\n", []Var{{"A", `$HOME $(id) \n it's "x"`}}},
		{"single quotes", `A=' $X \n "#" ' # c` + "\n", []Var{{"A", ` $X \n "#" `}}},
		{"double quotes", `A=" $X # it's "` + "\n", []Var{{"A", " $X # it's "}}},
		{"double-quote escapes", `A="a\n\r\t\"\\\$\x\'"` + "\n", []Var{{"A", "a\n\r\t\"\\$\\x\\'"}}},
		{"multi-line", "A=\"one\n# two\nB=3\"\nC='x\n\ny'\n", []Var{{"A", "one\n# two\nB=3"}, {"C", "x\n\ny"}}},
		{"last wins", "A=1\nB=2\nA=3\n", []Var{{"A", "3"}, {"B", "2"}}},
		{"CRLF", "A=1\r\nB='x\r\ny'\r\n\r\n", []Var{{"A", "1"}, {"B", "x\ny"}}},
		{"BOM", "\ufeffA=1\n", []Var{{"A", "1"}}},
		{"non-UTF-8 kept", "A=\xff\xfe\n", []Var{{"A", "\xff\xfe"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse([]byte(tt.src))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Parse = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestParseErrors checks the line and reason of each error, and that no error repeats
// anything from the file: every input holds the marker s3cret.
func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, src string
		line      int
		reason    string
	}{
		{"no equals sign", "A=1\n\ns3cret\n", 3, `missing "="`},
		{"export without value", "export s3cret\n", 1, `missing "="`},
		{"empty name", "=s3cret\n", 1, "invalid variable name"},
		{"name with dash", "s3cret-key=s3cret\n", 1, "invalid variable name"},
		{"name starting with digit", "1A=s3cret\n", 1, "invalid variable name"},
		{"name with space", "s3cret A=1\n", 1, "invalid variable name"},
		{"non-ASCII name", "É=s3cret\n", 1, "invalid variable name"},
		{"unclosed single quote", "A=1\nB='s3cret\n\nC=2\n", 2, "missing closing '"},
		{"unclosed double quote", "A=1\r\nB=\"s3cret\r\n", 2, `missing closing "`},
		{"escaped closing quote", `B="s3cret\"`, 1, `missing closing "`},
		{"backslash at the end", `B="s3cret\`, 1, `missing closing "`},
		{"text after quote", "A='x'\nB=\"s3cret\n\"s3cret\n", 3, "text after the closing quote"},
		{"comment right after quote", "A='s3cret'#s3cret\n", 1, "text after the closing quote"},
		{"line after multi-line value", "A='s3cret\n\n'\ns3cret\n", 4, `missing "="`},
		{"NUL", "A=1\nB=s3cret\x00\n", 2, "NUL byte"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vars, err := Parse([]byte(tt.src))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("Parse = %q, %v; want a *ParseError", vars, err)
			}
			if vars != nil {
				t.Errorf("Parse returned variables with an error: %q", vars)
			}
			if pe.Line != tt.line || !strings.Contains(pe.Reason, tt.reason) {
				t.Errorf("error = %v, want line %d and %q", err, tt.line, tt.reason)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error repeats the file's content: %v", err)
			}
		})
	}
}
