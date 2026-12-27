package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Tarektouati/made/internal/display"
	"github.com/Tarektouati/made/internal/selfupdate"
)

// selfUpdateBaseURL replaces github.com for made self-update; tests point it at a
// local server.
var selfUpdateBaseURL = ""

// detectInstall describes the running binary for made self-update; tests replace it.
var detectInstall = selfupdate.Current

// selfUpdate runs made self-update with args, the words after "self-update", and
// returns the exit code: 0 when made was updated or already current, or for a dry
// run; 2 for a usage error; otherwise one of the selfupdate.Exit codes. The version
// and the flags may come in any order.
func selfUpdate(args []string, stdout, stderr io.Writer) int {
	var dryRun, allowUnsigned bool
	sfs := flag.NewFlagSet("made self-update", flag.ContinueOnError)
	sfs.SetOutput(io.Discard)
	sfs.BoolVar(&dryRun, "dry-run", false, "print what would happen without changing anything")
	sfs.BoolVar(&allowUnsigned, "allow-unsigned", false, "install a release from "+selfupdate.LastUnsignedVersion+" or older, which is not signed, with the checksum check only")
	sfs.Usage = func() {}
	var versions []string
	for rest := args; ; {
		if err := sfs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprintf(stdout, "Usage: made self-update [vX.Y.Z] [--dry-run] [--allow-unsigned]\n\n")
				fmt.Fprintf(stdout, "Replace made with the latest release, or with release vX.Y.Z (which may be older).\n")
				fmt.Fprintf(stdout, "The release's checksums.txt must be signed with the made release key.\n")
				fmt.Fprintf(stdout, "Installs from Homebrew or go install are left to those tools.\n\n")
				printOptions(stdout, sfs, selfUpdateOptions)
				return 0
			}
			fmt.Fprintf(stderr, "made: %s (see made self-update --help)\n", flagError(sfs, rest, err))
			return 2
		}
		if sfs.NArg() == 0 {
			break
		}
		// Parse stops at the first word that is not a flag, or after "--", which ends
		// the flags for good.
		if i := len(rest) - sfs.NArg() - 1; i >= 0 && rest[i] == "--" {
			versions = append(versions, sfs.Args()...)
			break
		}
		versions = append(versions, sfs.Arg(0))
		rest = sfs.Args()[1:]
	}
	if len(versions) > 1 {
		fmt.Fprintln(stderr, "made: self-update takes at most one version")
		return 2
	}
	target := ""
	if len(versions) == 1 && versions[0] != "latest" {
		// A pre-release would be installed as a development build, which made
		// self-update then refuses to replace.
		var err error
		if target, err = selfupdate.NormalizeTag(versions[0]); err != nil || !selfupdate.IsRelease(target) {
			fmt.Fprintf(stderr, "made: invalid version %q: give a release such as v1.2.3\n", versions[0])
			return 2
		}
	}

	in := detectInstall(resolveVersion(), version != "")
	if m := selfupdate.Detect(in); m != selfupdate.Manual {
		fmt.Fprintf(stderr, "made: %s\n", display.Escape(selfupdate.Refusal(m, in)))
		return selfupdate.ExitNotSelfUpdatable
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	u := selfupdate.Updater{
		Client:        selfupdate.Client{BaseURL: selfUpdateBaseURL},
		Exe:           in.Exe,
		Current:       in.Version,
		Target:        target,
		GOOS:          in.GOOS,
		GOARCH:        in.GOARCH,
		DryRun:        dryRun,
		AllowUnsigned: allowUnsigned,
		Stdout:        stdout,
		Stderr:        stderr,
	}
	if err := u.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "made: %s\n", display.EscapeErr(err))
		code := selfupdate.ExitFailure
		var ue *selfupdate.Error
		if errors.As(err, &ue) {
			code = ue.Code
			if ue.Hint != "" {
				fmt.Fprintf(stderr, "made: hint: %s\n", ue.Hint)
			}
		}
		return code
	}
	return 0
}
