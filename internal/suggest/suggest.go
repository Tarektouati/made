// Package suggest finds the names a mistyped one was probably meant to be.
package suggest

import (
	"cmp"
	"slices"
	"strings"
)

const (
	maxNames  = 3 // suggestions returned
	maxEdits  = 3 // edits allowed, however long the names are
	minPrefix = 2 // characters typed before a prefix counts as a match
)

// Names returns the names typed was probably meant to be, closest first and at most
// maxNames of them. A name is close when it starts with typed, or when few edits
// separate the two: one per three characters of the longer one, up to maxEdits. On
// equal distance a name that starts with typed comes first, then the order of names
// decides. Letter case is ignored and lengths count characters, not bytes.
func Names(typed string, names []string) []string {
	type match struct {
		name   string
		edits  int
		prefix bool
	}
	in := fold(typed)
	var matches []match
	for _, name := range names {
		n := fold(name)
		prefix := len(in) >= minPrefix && len(n) >= len(in) && slices.Equal(n[:len(in)], in)
		if prefix {
			// The rest of the name is all that is missing.
			matches = append(matches, match{name, len(n) - len(in), true})
			continue
		}
		limit := min(max(len(in), len(n))/3, maxEdits)
		// The lengths differ by at least that many edits: skip the slow comparison.
		if max(len(in), len(n))-min(len(in), len(n)) > limit {
			continue
		}
		if d := distance(in, n); d <= limit {
			matches = append(matches, match{name, d, false})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int {
		if c := cmp.Compare(a.edits, b.edits); c != 0 {
			return c
		}
		switch {
		case a.prefix == b.prefix:
			return 0
		case a.prefix:
			return -1
		}
		return 1
	})
	var closest []string
	for _, m := range matches[:min(len(matches), maxNames)] {
		closest = append(closest, m.name)
	}
	return closest
}

// fold returns the characters of s in lower case.
func fold(s string) []rune { return []rune(strings.ToLower(s)) }

// distance counts the edits that turn a into b: adding, removing or replacing a
// character, or swapping two adjacent ones (the optimal string alignment distance).
func distance(a, b []rune) int {
	// Rows of the edit table for the last two prefixes of a and the current one.
	older, prev, cur := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			replace := prev[j-1]
			if a[i-1] != b[j-1] {
				replace++
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, replace)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], older[j-2]+1)
			}
		}
		older, prev, cur = prev, cur, older
	}
	return prev[len(b)]
}
