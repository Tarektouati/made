# CLI reference

The full command-line reference: flags, subcommands, exit codes, machine-readable
output, how arguments reach a task, environment files, the new-version notice, and environment variables. [← Back to README](../README.md)

## Synopsis

```
made [-f file] [--env-file path] [--no-chdir] [--dry-run] [--timeout duration] [-l] [-V] [task [--] [args...]]
made [-f file] -l [--json]
made [-f file] --check [--strict] [--host] [--format <text|json|github>]
made init [--force]
made completion <bash|zsh|fish>
made self-update [vX.Y.Z] [--dry-run] [--allow-unsigned]
made --skill
```

| Flag | Default | Description |
|---|---|---|
| `-f`, `--file` | nearest `Madefile.md` | Markdown file to read tasks from: any readable file but a directory, including a pipe (`-f <(…)`, `-f /dev/stdin`), whose tasks run in the current directory. Without `-f`, `made` uses the `Madefile.md` in the current directory or the closest parent directory, up to the repository root (or `$HOME` or the filesystem root outside a repository; a parent directory's Madefile must be yours and not writable by others; see [How it works](how-it-works.md)) |
| `--env-file` | | Load variables for the task from a `.env` file, a path relative to the current directory. Variables already set win; no file is ever loaded without this flag. See [Environment files](#environment-files) |
| `--no-chdir` | | Run the task in the current directory instead of the task file's directory |
| `--dry-run` | | Print what the task would run (file, directory, interpreter, arguments, script) without running it; see [Dry run](#dry-run) |
| `--timeout` | no limit | Stop the task if it runs longer than this duration (`30s`, `5m`, `1h30m`) and exit with `124`; see [Timeout](#timeout) |
| `--check` | | Check the task file for problems instead of running a task; see [Checking a Madefile](checking.md) |
| `--strict` | | With `--check`, fail on warnings too |
| `--host` | | With `--check`, also check that each task's interpreter is on PATH; see [Checking against this machine](checking.md#checking-against-this-machine) |
| `-l`, `--list` | | List available tasks and exit |
| `--format` | `text` | With `-l` or `--check`, print as `text`, `json` (a versioned object; see [Machine-readable output](#machine-readable-output)), or, with `--check` only, `github` (GitHub Actions annotations) |
| `--json` | | Shorthand for `--format json` |
| `-V`, `--version` | | Print the version and exit |
| `--skill` | | Print an agent skill (`SKILL.md`) that teaches AI coding agents to use `made`, and exit; see [`made --skill`](#made---skill) |
| `-h`, `--help` | | Print usage to stdout and exit |
| `task` | | Name of the task to run (the H3 heading text) |
| `args` | | Passed to the task's script as positional parameters |

Long flags also work with a single dash (`-file`, `-list`).

## Subcommands

**`made init`** writes a starter `Madefile.md` (a short header and one `hello`
task) in the current directory and prints `made: created Madefile.md`. It needs no
existing task file. If `Madefile.md`, `madefile.md`, or `MADEFILE.md` already exists
in the current directory, it exits with `1` and leaves the file alone; parent
directories are not checked, so you can create a nested Madefile on purpose. It
takes no top-level flags (such as `-f`, `-l` or `--no-chdir`) and no arguments;
these exit with `2`. `init` is reserved: a task named `init` cannot be
run with `made init`, so give it another name.

The generated file starts with `<!-- made vX.Y.Z -->`, which records the version of
`made` that created it. The comment is invisible when the Markdown is rendered, and
it is safe to edit or delete. Local `dev` builds leave it out.

**`made init --force`** overwrites the existing file with the starter template
instead, keeping its name (so a `madefile.md` stays `madefile.md`), and prints
`made: overwrote <name>`. The file is rewritten in place, so if it is a hard link,
every other name for it shows the template too. If several Madefile names exist, only the one `made`
reads (`Madefile.md`, then `madefile.md`, then `MADEFILE.md`) is overwritten; the
others are named on stderr and left unchanged. Directories with these names are
not Madefiles and are never overwritten. A Madefile name that is a **symlink** is
not overwritten, even with `--force`: `made` exits with `1` and leaves the link and
its target alone. The flag goes after `init`. With no existing Madefile, it behaves
like plain `made init`. If `Madefile.md` exists but is not a regular file (a
directory, a broken symlink, or a symlink to a directory), `made init` and
`made init --force` exit with `1` and say what it is; remove it first.

**`made completion <shell>`** prints the completion script for `bash`, `zsh`, or
`fish` (see [Shell completion](installation.md#shell-completion)). Like `init`, it needs no task
file, takes no top-level flags, and is reserved: a task named `completion` cannot be run with
`made completion`.

**`made self-update`** replaces the running `made` with the latest release, after
verifying the signature of its `checksums.txt` and its checksum and checking that the
new binary runs, and prints
`made: updated v0.6.0 -> v0.7.0`. If `made` is already the latest release it prints
`made: v0.7.0 is the latest version`; it never installs an older release unless you
name one, as in `made self-update v0.6.0` (`0.6.0` works too). Only releases
(`vX.Y.Z`) can be named: a pre-release such as `v0.7.0-rc.1` would install as a
development build, which `made self-update` could not replace later. `--dry-run` prints
the release, the download URL and the binary that would be replaced, and whether its
directory is writable, without downloading or changing anything. Releases `v0.8.0`
and older are not signed and are refused unless you pass `--allow-unsigned`, which
checks only their checksum and prints a warning; it never skips the signature check of
a later release. The version and the flags may come in any order. Binaries installed
with Homebrew or `go install`, development builds and
[Windows](installation.md#windows-best-effort) are not replaced: `made` prints the
command to use instead. Like `init`, it needs no task file, takes no top-level flags,
and is reserved: a task named `self-update` cannot be run with `made self-update` (a
task named `update` still runs). See [Updating](installation.md#updating) for details.

| Exit code | `made self-update` |
|---|---|
| `0` | Updated, already the latest (or requested) release, or a dry run |
| `1` | A download, signature, checksum, extraction or verification failure, an unsigned release (`v0.8.0` or older) without `--allow-unsigned`, or the binary could not be replaced; nothing was changed |
| `2` | Usage error: an unknown flag, more than one version, or a version that is not a release `vX.Y.Z` |
| `3` | This install is managed elsewhere (Homebrew, `go install`), is a development build, or has no release archive ([Windows](installation.md#windows-best-effort)); the command to use is printed |
| `4` | The binary's directory is not writable; run `sudo made self-update` or reinstall with `install.sh` |

### `made --skill`

`made --skill` prints an agent skill on stdout and exits with `0`: a `SKILL.md`
that teaches AI coding agents the Madefile format, the fence languages, the
commands to use (`--list --json`, `--dry-run`, `--check --format json`) and the
trust model. Save it where your agent loads skills, for example
`made --skill > ~/.claude/skills/made/SKILL.md`. The frontmatter names the skill
`made`, says when an agent should use it, and records the `made` version that
printed it in `metadata.version` (`dev` for a development build), so you can tell
a stale copy from `made --version`.

Like `--version`, it reads no task file, so it works in any directory, never
refuses a parent directory's Madefile, and shows no new-version notice. It takes
no other flags and no arguments; these exit with `2`. If stdout can't be
written (a full disk, for example), it prints `made: writing skill: <error>` and
exits with `1`, so a truncated copy is not mistaken for a whole one. After a task name,
`--skill` is passed to the task like any other argument.

## Listing and exit codes

Running `made` with no task lists the tasks, same as `--list`. When a task runs,
`made` exits with the script's exit code, so it composes with `&&`, CI steps, and
git hooks (see [Pre-commit and prek](pre-commit.md)). A task killed by signal
n makes `made` exit with `128+n`, as shells report it: `137` for `kill -9`, `141` for
`SIGPIPE` (e.g. `made task | head -1`). A task stopped by `--timeout` exits with `124` (see [Timeout](#timeout)). An unknown task prints an error and the task list, and exits with `1`; when up to three task names are close to what was typed (a small typo, different letter case, or a name that starts with it), a `made: hint: did you mean "build"?` line on stderr names them first. `--dry-run` exits like a run that could not start the task, and `0` otherwise (see [Dry run](#dry-run)). A Madefile found in a parent directory that someone else owns or could change is refused with `1` (see [How it works](how-it-works.md)). A task whose code block is empty or blank exits with `1` without running anything. If the task's interpreter can't be started, `made` exits with `127` (not on `PATH`) or `126` (found but not executable); see [Supported languages](languages.md). It also exits with `126` when the OS refuses to start the task because the script, or the task's arguments plus environment, are too large; see [How it works](how-it-works.md).
`-l`/`--list` always lists and ignores any task name after it, even an unknown one:
`made -l build` lists the tasks without running `build`.

A task whose name an earlier task already has is left out of the list, since only
the first one runs, and so is a task with an empty name. Running or listing such a
file prints one warning per left-out task on stderr, for example
`made: task "dup" is defined again at line 9; only the first (line 3) runs`; the
exit code does not change. `made --check` reports the same tasks as errors (see
[Checking a Madefile](checking.md)).

A closed stdout or stderr (`made build >&-`) is not reported: the Go runtime reopens
it as `/dev/null` before `made` starts, so the output is discarded and `made` exits
with the task's code. Use `>/dev/null` to discard output on purpose.

The task list aligns descriptions by terminal display width, so CJK and emoji task
names line up. An emoji sequence (a ZWJ sequence such as 👨‍👩‍👧, a skin tone, a
flag) counts as one two-cell emoji, the way terminals that cluster graphemes draw it
(iTerm2, Terminal.app, Ghostty, WezTerm, kitty). Terminals that draw each code point
separately, and ambiguous-width characters, may still be off.

## Timeout

`made --timeout 5m task [args...]` stops the task if it is still running after five
minutes, so a hung task cannot block a CI job or a git hook. `made` then prints a
message on stderr and exits with `124`, like `timeout(1)`:

```
$ made --timeout 5m test
made: task "test" timed out after 5m0s
```

The whole task is stopped, not only its interpreter, the way a `SIGTERM` sent to
`made` stops it: `SIGTERM` first, then `SIGKILL` for whatever is still running 3 seconds
later (see [How it works](how-it-works.md)). `made` prints the message and exits once
that is done, so up to 3 seconds after the timeout. Ctrl-C during those seconds sends
`SIGKILL` right away.

- The value is a number with a unit, or several: `90s`, `5m`, `1h30m`, `500ms`. Zero, a
  negative or empty value (an unset variable, for example) and a number without a unit
  exit with `2` and run nothing.
- A task that finishes in time keeps its own exit code. One that has timed out gives
  `124` even if it handles `SIGTERM` and exits with `0`, or has to be killed. A task can
  also exit with `124` itself; only a timeout prints the message.
- If `made` receives a signal before the timeout, the timeout no longer applies and `made`
  exits as it does without one (usually `128+n`; see [How it works](how-it-works.md)).
- The time counts from the start of the task, so it does not cover reading an
  [`--env-file`](#environment-files), which waits for a slow pipe.
- `--timeout` goes before the task name; after it, it is passed to the task. It needs a
  task and can't be combined with `-l`, `-V`, `--check`, `--skill`, `--format` or
  `--json`, or `init`, `completion` and `self-update`; these exit with `2`. With
  `--dry-run` the value is checked but not shown, as nothing runs.
- On [Windows](installation.md#windows-best-effort) only the interpreter is stopped, at
  once; processes the task started, and with Git Bash the script itself, may keep
  running.

## Dry run

`made --dry-run task [args...]` shows what `made task [args...]` would run, without
running it: the task file and the task's line, the working directory, the
interpreter's absolute path, the full argument vector one element per line, and the
script. It reads the task file exactly like a run, so `-f`, `--env-file`, `--no-chdir`, the task's
arguments and the [parent Madefile check](how-it-works.md) all apply, and the
command it prints is built by the same code that starts the real one.

```
$ made --dry-run deploy production
file:        /home/me/project/Madefile.md:12
task:        deploy
dir:         /home/me/project
interpreter: /usr/bin/bash
argv:
  /usr/bin/bash
  -e
  -o
  pipefail
  -c
  <script>
  made
  production
script:
env="${1:-staging}"
echo "deploying to $env"
```

The script argument is shown as `<script>` in the list and in full after `script:`,
including the space `made` adds before a script that starts with `-` or `+`. The
output is escaped for the terminal: newlines and tabs in the script are kept, but
control characters (an `ESC` sequence, a carriage return) and invisible ones (bidi
controls, zero-width spaces) are shown as escapes such as `\x1b`, `\r` or `\u202e`.
A character that an interpreter may take as the end of a line (a lone carriage return,
which Python and Node do, a vertical tab, a form feed, `U+0085`, `U+2028` or
`U+2029`) is shown escaped and followed by a line break, so code after it, for
example after `\r` in a comment, appears on its own line rather than looking like
part of the comment. An empty argument is shown as `""`, and one
that starts or ends with a space is put in double quotes. A task file read from a
pipe, or `--no-chdir`, shows the current directory.

With [`--env-file`](#environment-files), the file's path and the names of its variables
come before `argv:`, never their values. A variable that is already set, so not loaded
from the file, is marked:

```
env-file:    /home/me/project/.env
env:
  API_KEY
  HOME (already set, not loaded)
```

A file without variables shows `env:         (none)`.

`--dry-run` exits with `0` when the task would start. A task that could not fails
the dry run exactly like a real run, with the same message and no command printed:
an unknown task exits with `1` and lists the tasks, a missing interpreter with `127`, one that is not
executable with `126`, and an unsupported language, an empty script or one with a
NUL byte with `1`. `--dry-run` needs a task name and can't be combined with `-l`,
`--format` or `--json`, `-V`, `--check`, or `init`, `completion` and `self-update`;
these exit with `2`.

A dry run cannot see everything that happens when the task starts: `PATH` or the
interpreter can change in between, an interpreter whose `#!` line is broken still
fails, and a script or arguments too large for the OS (exit `126`, see
[How it works](how-it-works.md)) are only refused by the real run.

## Machine-readable output

For editors, scripts, CI and agents, `made -l` and `made --check` can print a
stable format instead of the text meant for people. Choose it with
`--format text|json|github`; `--json` is shorthand for `--format json`. `text` is
the default.

```sh
made -l --json | jq -r '.tasks[].name'
made --check --format json
made --check --format github   # in a GitHub Actions step
```

The flags only change what `made` prints on stdout; exit codes stay as they
are. `--format` with no task lists, like plain `made`, so `made --json` works too.
These exit with `2`:

- an unknown `--format` value;
- `--json` together with a `--format` other than `json`;
- `--format github` without `--check`;
- `--format` or `--json` with a task to run (also with `--dry-run`), `--list-names` or `-V`;
- `--format` or `--json` with `init`, `completion` or `self-update`.

### JSON

The output is one JSON object on one line, ending with a newline. `made -l --json`:

```json
{"version":1,"file":"Madefile.md","tasks":[{"name":"build","description":"Compiles all packages.","language":"bash","line":4}]}
```

| Field | Meaning |
|---|---|
| `version` | Schema version, `1` |
| `file` | The task file, as `made` resolved it: a bare name in the current directory, the full path of a parent directory's Madefile, or the `-f` value as given |
| `tasks` | The tasks `made -l` lists, in file order; `[]` when there are none. Not all of them can be run by name; see below |
| `tasks[].name` | The task name, as you type it to run the task |
| `tasks[].description` | The text between the heading and the code block, newlines kept; `""` if there is none |
| `tasks[].language` | The code fence language as written (`bash`, `python`, …) |
| `tasks[].line` | The 1-based line of the task's heading |

To run a listed task, pass its `name` after `--`: `made -- <name> [args...]`.
The `--` lets a name that starts with `-` run too, which `made <name>` would read
as a flag. The list also holds tasks that can't be run by name:

- a task named `init`, `completion` or `self-update`: `made init`, and also
  `made -- init`, run the subcommand instead;
- a task whose `language` is not one of the [supported languages](languages.md),
  or whose code block is empty: running it fails with exit `1`.

`made --check` reports all of these (see [Rules](checking.md#rules)). A field
such as `runnable` may be added within `version` 1 to mark them.

`made --check --format json`:

```json
{"version":1,"file":"Madefile.md","errors":1,"warnings":0,"diagnostics":[{"line":12,"severity":"error","rule":"duplicate-task","message":"\"build\" already defined at line 4"}]}
```

| Field | Meaning |
|---|---|
| `version`, `file` | As for `-l` |
| `errors`, `warnings` | How many diagnostics have each severity |
| `diagnostics` | The findings, sorted by line; `[]` for a clean file, which still prints the object |
| `diagnostics[].line` | The 1-based line, or `0` for a finding about the whole file (`file-too-large`, `parse-timeout`) |
| `diagnostics[].severity` | `error` or `warning` |
| `diagnostics[].rule` | The rule name; see [Rules](checking.md#rules) |
| `diagnostics[].message` | The message, as the text format prints it after the rule |

Within `version` 1, fields may be added but are never removed, renamed or given a
new meaning, so ignore fields you don't know. A change that breaks this raises
`version`. The task's script is not part of the output.

Strings are the values `made` parsed, not the text shown in a terminal: JSON
escapes control characters, but a name or description may still hold invisible
or bidirectional Unicode characters. Sanitise them before you show them to
someone.

Strings are UTF-8. Bytes in the task file that are not valid UTF-8 come out as
U+FFFD (`�`) in names, descriptions and messages. A name listed that way still
runs its task, because `made` makes the same replacement in the name it is given.

### GitHub Actions annotations

`made --check --format github` prints one
[workflow command](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands)
per finding, so each one shows up as an annotation on the file in the run and
the pull request. The usual summary line follows. A clean file prints nothing.

```
::error file=Madefile.md,line=12,title=made%3A duplicate-task::"build" already defined at line 4
::warning file=Madefile.md,line=20,title=made%3A extra-code-block::ignored: task "test" runs only its first code block (line 16)
2 problems (1 error, 1 warning)
```

- `error` findings print as `::error`, `warning` findings as `::warning`.
  `--strict` changes only the exit code.
- `file` is relative to `$GITHUB_WORKSPACE` when the task file is inside it, so
  annotations land on the right file even when `made` runs in a subdirectory.
  Otherwise it is the path as resolved.
- `line` is left out for a finding about the whole file.
- GitHub shows at most
  [10 error and 10 warning annotations per step](https://docs.github.com/en/rest/checks/runs)
  and drops the rest. The summary line still counts every finding; run
  `made --check` without `--format` to see them all.
- Values are escaped as the GitHub Actions toolkit does: `%`, CR and LF in the
  message, and also `:` and `,` in `file` and `title`. A Madefile therefore
  cannot end an annotation early or inject a workflow command of its own.

### Errors

When `made` cannot get as far as listing or checking, for example with no
Madefile, a file it can't read, a parent directory's Madefile it refuses, or a
Madefile `-l` can't parse, it prints the usual message on stderr, prints nothing
on stdout, and exits as it would with `text`. Check the exit code before you
parse stdout. Warnings such as a task defined twice also stay on stderr, so
stdout holds only the JSON or the annotations. Problems `--check` itself reports
(`file-too-large`, `parse-timeout`, `nesting-too-deep`) come out in the chosen
format.

## Passing arguments

Everything after the task name is passed to the script: `$1`, `"$@"` in shell tasks,
`$argv` in fish, `sys.argv[1:]` in Python, `process.argv.slice(1)` in Node, `ARGV` in
Ruby, and `@ARGV` in Perl.

The zero-th element is not the script name: in `sh` and `bash` tasks `$0` is `made`,
Python's `sys.argv[0]` is `-c`, and Ruby's and Perl's `$0` is `-e`. Node's `process.argv`
has no script entry, so `process.argv.slice(1)` is exactly your arguments.

Flags for `made` itself go before the task name; anything
after it, including `-x`-style flags, belongs to the task. A single `--` right after
the task name is optional and dropped (`made test -- -run Foo`). A task whose name
starts with `-` must come after `--` (`made -- -x`); otherwise `made` reads it as one of
its own flags.

````markdown
### deploy
Deploys to an environment (default: staging).
```bash
env="${1:-staging}"
echo "deploying to $env"
```
````

```sh
made deploy            # deploying to staging
made deploy production # deploying to production
```

## Environment files

A task inherits `made`'s environment. `--env-file <path>` adds the variables of a `.env`
file to it, for that run only:

```sh
made --env-file .env deploy
```

`made` never loads such a file by itself, and a Madefile cannot ask for one: the
variables can change what a task does or even run code (`BASH_ENV`, `NODE_OPTIONS`), so
only pass a file you trust. `made` does not check who owns it.

**Path.** It is relative to the current directory, like `-f`, not to the task file's
directory: from a subdirectory, pass `../.env`. Any readable file but a directory works,
including a pipe, so secrets need not be on disk (`--env-file <(…)`). The limit is
10 MiB. The flag can be given only once.

**Precedence.** A variable already set in the environment wins over the file, even when
it is set to an empty value: `API_KEY= made --env-file .env deploy` runs `deploy` with an
empty `API_KEY`. Within the file, the last value of a name wins.

**What it affects.** Only the task sees the variables. `made` itself does not: it looks
up the task's interpreter on its own `PATH`, whatever the file says, and the variables
[it reads](#environment-variables) must be set in its environment.

**Format.** One `NAME=value` per line:

```sh
# a comment
API_URL=https://example.com/#top   # a comment too: a space comes before the #
export REGION=eu-west-1            # "export" is allowed and ignored
GREETING='literal: $HOME, \n and # stay as they are'
MESSAGE="line one\nline two"
KEY="-----BEGIN KEY-----
abc
-----END KEY-----"
EMPTY=
```

- A name has letters, digits and `_`, and does not start with a digit. Whitespace around
  the name and the value is dropped.
- An unquoted value is taken literally, up to a `#` that follows whitespace.
- A value in single quotes is taken literally. In double quotes, `\n`, `\r`, `\t`, `\"`,
  `\\` and `\$` are escapes, and any other backslash is kept. Both kinds may span lines,
  and only a comment may follow the closing quote, after a space.
- Nothing is expanded: `$HOME` and `$(cmd)` are plain text.
- LF and CRLF line endings and a UTF-8 byte order mark are accepted.

A file that cannot be read, or any other line, stops `made` with exit `1` before the task
starts. The error gives the file and the line number, never the text of the line:
`made: cannot parse .env: line 3: missing "="`.

`--env-file ""` and a second `--env-file` exit with `2`. Like `--no-chdir`, the flag is
ignored, and the file not read, when no task runs (`-l`, `-V`, `--check`); `init`,
`completion`, `self-update` and `--skill` refuse it.

## New-version notice

When a newer release is out, listing or running tasks prints one line on stderr
after the task finishes, naming the upgrade command for how `made` was installed:

```
made: v0.7.0 is available (you have v0.6.0); run made self-update
```

The notice never changes stdout or the exit code, and it is shown at most once a
day. It comes from a small cache (`made/update-check.json` in the user cache
directory: `~/Library/Caches` on macOS, `$XDG_CACHE_HOME` or `~/.cache` on Linux,
`%LocalAppData%` on Windows) holding the time of the last check and the latest
release seen. When that check is more than a day old, `made` refreshes it in the
background with one GET to GitHub's `releases/latest` URL and a one-second timeout.
It never waits for that request, so the result shows on a later run. A check that
gets an answer, even an error, is not repeated for a day; one cut short because
`made` exited first is retried after an hour. So the notice needs one run that lasts
long enough for the request to finish (typically well under a second); a task
usually does. Being offline, DNS or proxy failures and rate limits are silent.

There is no notice, and no request, for `--list-names`, `completion`, `init`,
`--check`, `-V`/`--version`, `--skill`, `self-update` or `--help`; when stdout or stderr is
not a terminal (piped or redirected); when `CI` is set; for development builds
and pseudo-versions; and when the latest release is a pre-release. See
[Updating](installation.md#new-version-notice) for what is sent.

## Environment variables

| Variable | Effect |
|---|---|
| `MADE_NO_UPDATE_CHECK` | Any non-empty value (for example `1`) turns off the [new-version notice](#new-version-notice) and its check |
| `NO_UPDATE_NOTIFIER` | Same as `MADE_NO_UPDATE_CHECK`; the variable other command-line tools honour |
| `CI` | When set, to any value, there is no new-version notice or check |
