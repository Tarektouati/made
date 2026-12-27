package suggest

import (
	"slices"
	"testing"
)

func TestNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		typed string
		names []string
		want  []string
	}{
		{"swap", "biuld", []string{"build", "test"}, []string{"build"}},
		{"missing letter", "buld", []string{"build"}, []string{"build"}},
		{"extra letter", "buuild", []string{"build"}, []string{"build"}},
		{"wrong letter", "tesk", []string{"test"}, []string{"test"}},
		{"nothing close", "deploy", []string{"build", "test"}, nil},
		{"no names", "build", nil, nil},
		{"empty", "", []string{"a", "ab", "abc"}, nil},

		{"length 2 allows no edit", "ab", []string{"ac"}, nil},
		{"length 3 allows 1", "abc", []string{"abd"}, []string{"abd"}},
		{"length 5 refuses 2", "abcde", []string{"abcxy"}, nil},
		{"length 6 allows 2", "abcdef", []string{"abcdxy"}, []string{"abcdxy"}},
		{"length 8 refuses 3", "abcdefgh", []string{"abcdexyz"}, nil},
		{"length 9 allows 3", "abcdefghi", []string{"abcdefxyz"}, []string{"abcdefxyz"}},
		{"never more than 3", "abcdefghijkl", []string{"abcdefghwxyz"}, nil},
		{"the longer name sets the limit", "ac", []string{"abc"}, []string{"abc"}},

		{"prefix", "vuln", []string{"vulncheck"}, []string{"vulncheck"}},
		{"prefix of 2", "vu", []string{"vulncheck"}, []string{"vulncheck"}},
		{"prefix of 1", "v", []string{"vulncheck"}, nil},
		{"name is a prefix of typed", "test-foo", []string{"test"}, nil},

		{"closest first", "tes", []string{"test-pkg", "test"}, []string{"test", "test-pkg"}},
		{"prefix wins a tie", "tes", []string{"yes", "test"}, []string{"test", "yes"}},
		{"file order on a tie", "bat", []string{"cat", "bar", "bit"}, []string{"cat", "bar", "bit"}},
		{"at most 3", "bat", []string{"cat", "bar", "bit", "hat"}, []string{"cat", "bar", "bit"}},
		{"cap keeps the closest", "bat", []string{"cat", "bar", "bit", "BAT"}, []string{"BAT", "cat", "bar"}},

		{"case", "BUILD", []string{"build"}, []string{"build"}},
		{"case kept in the result", "bulid", []string{"Build"}, []string{"Build"}},
		{"case in a prefix", "VULN", []string{"vulncheck"}, []string{"vulncheck"}},

		{"accent is one edit", "cafe", []string{"café"}, []string{"café"}},
		{"accented case", "ÉTÉ", []string{"été"}, []string{"été"}},
		{"length in characters, not bytes", "测试", []string{"测验"}, nil},
		{"CJK prefix", "测试", []string{"测试全部"}, []string{"测试全部"}},
		{"CJK edit", "运行测验", []string{"运行测试"}, []string{"运行测试"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Names(tc.typed, tc.names); !slices.Equal(got, tc.want) {
				t.Errorf("Names(%q, %q) = %q, want %q", tc.typed, tc.names, got, tc.want)
			}
		})
	}
}

func TestDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"", "abc", 3},
		{"abc", "", 3},
		{"abc", "abc", 0},
		{"ab", "ba", 1},
		{"abcd", "badc", 2},
		{"kitten", "sitting", 3},
	} {
		if got := distance([]rune(tc.a), []rune(tc.b)); got != tc.want {
			t.Errorf("distance(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
