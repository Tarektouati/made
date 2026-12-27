package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Tarektouati/made/internal/lint"
	"github.com/Tarektouati/made/internal/parser"
	"github.com/Tarektouati/made/internal/suggest"
	"github.com/Tarektouati/made/internal/task"
)

// printSuggestion prints a hint naming the tasks that name was probably meant to be
// (find matched none), or nothing when none is close. Reserved names are left out:
// made init would scaffold a Madefile rather than run a task named init.
func printSuggestion(stderr io.Writer, tasks []task.Task, name string) {
	var names []string
	for _, t := range tasks {
		if !slices.Contains(lint.ReservedNames, t.Name) {
			names = append(names, t.Name)
		}
	}
	matches := suggest.Names(parser.NormalizeSpace(name), names)
	if len(matches) == 0 {
		return
	}
	for i, m := range matches {
		matches[i] = fmt.Sprintf("%q", m)
	}
	list := matches[len(matches)-1]
	if rest := matches[:len(matches)-1]; len(rest) > 0 {
		list = strings.Join(rest, ", ") + " or " + list
	}
	fmt.Fprintf(stderr, "made: hint: did you mean %s?\n", list)
}
