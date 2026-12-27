package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Tarektouati/made/internal/completion"
	"github.com/Tarektouati/made/internal/display"
)

// printUsage writes the made --help text to w; fs is made's own flag set.
func printUsage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, "Usage: made [-f file] [--env-file path] [--no-chdir] [--dry-run] [--timeout duration] [-l] [-V] [task [--] [args...]]\n")
	fmt.Fprintf(w, "       made [-f file] -l [--json]\n")
	fmt.Fprintf(w, "       made [-f file] --check [--strict] [--host] [--format <%s>]\n", formatNames("|"))
	fmt.Fprintf(w, "       made init [--force]\n")
	fmt.Fprintf(w, "       made completion <%s>\n", strings.Join(completion.Shells, "|"))
	fmt.Fprintf(w, "       made self-update [vX.Y.Z] [--dry-run] [--allow-unsigned]\n")
	fmt.Fprintf(w, "       made --skill\n\n")
	fmt.Fprintf(w, "Run a task defined as an H3 heading + code block in a Markdown file.\n")
	fmt.Fprintf(w, "`made init` creates a starter Madefile.md in the current directory;\n")
	fmt.Fprintf(w, "--force overwrites an existing one.\n")
	fmt.Fprintf(w, "`made completion <shell>` prints a shell completion script.\n")
	fmt.Fprintf(w, "`made self-update` replaces made with the latest release (or vX.Y.Z).\n")
	fmt.Fprintf(w, "`made --check` reports problems in the task file without running anything.\n")
	fmt.Fprintf(w, "`made --dry-run task` shows what the task would run without running it.\n")
	fmt.Fprintf(w, "`made --skill > SKILL.md` saves an agent skill for AI coding agents.\n\n")
	printOptions(w, fs, mainOptions)
}

// usageOption is one line of the options list in the usage text: an optional short
// name, the long name, and an optional argument placeholder.
type usageOption struct{ short, long, arg string }

// mainOptions are the flags shown by made --help, in display order. Flags left out
// (list-names) stay hidden.
var mainOptions = []usageOption{
	{short: "f", long: "file", arg: "file"},
	{long: "env-file", arg: "path"},
	{long: "no-chdir"},
	{long: "dry-run"},
	{long: "timeout", arg: "duration"},
	{long: "check"},
	{long: "strict"},
	{long: "host"},
	{short: "l", long: "list"},
	{long: "format", arg: "format"},
	{long: "json"},
	{short: "V", long: "version"},
	{long: "skill"},
	{short: "h", long: "help"},
}

// initOptions are the flags shown by made init --help.
var initOptions = []usageOption{
	{long: "force"},
	{short: "h", long: "help"},
}

// selfUpdateOptions are the flags shown by made self-update --help.
var selfUpdateOptions = []usageOption{
	{long: "dry-run"},
	{long: "allow-unsigned"},
	{short: "h", long: "help"},
}

// printOptions writes opts as an aligned "-s, --long <arg>  description" list. The
// description is the usage registered on fs for the long name; help is built into
// package flag and has no registration.
func printOptions(w io.Writer, fs *flag.FlagSet, opts []usageOption) {
	fmt.Fprintln(w, "Options:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, o := range opts {
		names := "    --" + o.long
		if o.short != "" {
			names = "-" + o.short + ", --" + o.long
		}
		if o.arg != "" {
			names += " <" + o.arg + ">"
		}
		desc := "print this help and exit"
		if f := fs.Lookup(o.long); f != nil {
			desc = f.Usage
		}
		fmt.Fprintf(tw, "  %s\t%s\n", names, desc)
	}
	_ = tw.Flush()
}

// flagError describes err, the error fs.Parse(args) returned, naming the flag as it
// was typed (flag's own errors drop a dash from --name). Parse leaves fs.Args() just
// past the failing argument, except for bad syntax such as ---x, which it rejects
// before consuming it.
func flagError(fs *flag.FlagSet, args []string, err error) string {
	rest := fs.Args()
	if strings.HasPrefix(err.Error(), "bad flag syntax") && len(rest) > 0 {
		return "unknown flag " + display.Escape(rest[0])
	}
	var arg string
	if i := len(args) - len(rest) - 1; i >= 0 {
		arg = args[i]
	}
	typed, _, hasValue := strings.Cut(arg, "=")
	f := fs.Lookup(strings.TrimPrefix(strings.TrimPrefix(typed, "-"), "-"))
	typed = display.Escape(typed)
	switch {
	case f == nil:
		return "unknown flag " + typed
	case !hasValue && !isBoolFlag(f):
		return "flag " + typed + " needs an argument"
	default:
		return "invalid value for flag " + typed
	}
}

// isBoolFlag reports whether f takes no argument, like -l.
func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// firstSetFlag returns the first flag set on fs's command line, written as "-x" or
// "--name", skipping the names in except; it returns "" if there is none.
func firstSetFlag(fs *flag.FlagSet, except ...string) string {
	var name string
	fs.Visit(func(f *flag.Flag) {
		if name != "" || slices.Contains(except, f.Name) {
			return
		}
		if len(f.Name) == 1 {
			name = "-" + f.Name
		} else {
			name = "--" + f.Name
		}
	})
	return name
}
