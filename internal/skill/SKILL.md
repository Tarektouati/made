---
name: made
description: "Run, list, check and write tasks in Madefile.md files with the made CLI. Use when the project has a Madefile.md and the user asks to run, list, check, add or edit its tasks, or mentions the made CLI or a Madefile. Not for general shell commands, Makefiles/GNU make, or other task runners (just, npm scripts)."
metadata:
  version: {{MADE_VERSION}}
---

# made

`made` runs tasks written in a Markdown file, `Madefile.md`. Each task is an H3
heading, an optional description, and a fenced code block. It is not GNU `make`:
there are no targets, dependencies or Makefiles.

## Check the installed version

This skill was written for the made version in `metadata.version`. Compare it with:

```bash
made --version
```

If they differ, refresh the skill with `made --skill > <path>/SKILL.md`, or trust the
binary: `made --help` is the authority for current syntax.

## Madefile format

~~~~markdown
# Tasks

### build
Compiles all packages.
```bash
go build ./...
```

### deploy
Deploys to the environment given as $1 (default: staging).
```sh
env="${1:-staging}"
./scripts/deploy "$env"
```
~~~~

- The H3 heading text is the task name. Text between the heading and the code
  block is its description. Only the first code block of a task runs.
- `made` uses `Madefile.md` (or `madefile.md`, `MADEFILE.md`) in the current
  directory, or the nearest parent directory up to the repository root. Use
  `-f <file>` (`--file`) to read another Markdown file.
- A task runs in the task file's directory; `--no-chdir` runs it in the current
  directory instead.
- A task inherits the environment. `--env-file <path>` also loads a `.env` file, relative
  to the current directory; variables already set win. No file is loaded without it.
- To add a task, append an H3 heading, a one-line description and one fenced code
  block. Then run `made --check`.

## Fence languages

| Fence | Runs with |
|---|---|
| none, `bash`, `shell` | `bash -e -o pipefail -c` |
| `sh` | `sh -e -c` |
| `zsh` | `zsh -e -o pipefail -c` |
| `fish` | `fish -c` |
| `python`, `python3` | `python3 -c` (`python` falls back to `python -c`) |
| `node`, `js`, `javascript` | `node -e` |
| `ruby` | `ruby -e` |
| `perl` | `perl -e` |

Other languages are rejected. Everything after the task name reaches the script as
its arguments:

- shell: `$1`, `"$@"` (in `sh` and `bash`, `$0` is `made`, not the script); fish: `$argv`
- Python: `sys.argv[1:]` (`sys.argv[0]` is `-c`)
- Node: `process.argv.slice(1)`; not `slice(2)`, which drops the first argument
- Ruby: `ARGV`; Perl: `@ARGV`

## Commands

| Command | What it does |
|---|---|
| `made --list --json` | List tasks as JSON (prefer this to parse; `-l` / `--list` alone prints text for people) |
| `made --dry-run <task> [args...]` | Show what the task would run, without running it |
| `made <task> [--] [args...]` | Run a task; everything after the name goes to the script |
| `made --timeout 5m <task> [args...]` | Run a task, but stop it and exit `124` if it runs longer than 5 minutes |
| `made --check` | Report problems in the task file; runs nothing |
| `made --check --strict` | Also fail on warnings |
| `made --check --host` | Also check that each task's interpreter is on PATH |
| `made init` | Create a starter Madefile.md in the current directory; `made init --force` overwrites one |

### Listing tasks

`made --list --json` (`--json` is shorthand for `--format json`) prints one line:

```json
{"version":1,"file":"Madefile.md","tasks":[{"name":"build","description":"Compiles all packages.","language":"bash","line":4}]}
```

Check `version` is `1`; ignore fields you don't know.

### Reviewing a task before running it

`made --dry-run <task> [args...]` prints labelled text and runs nothing: the task
file and line (`file:`), `task:`, the working directory (`dir:`), `interpreter:`,
the full `argv:` one element per line, and the `script:`. With `--env-file`, it also lists
the names of the file's variables, never their values. It fails with the same
message and exit code as the real run would (unknown task, missing interpreter), so
exit `0` means the task would start. There is no JSON form.

### Checking a Madefile

`made --check --format json` prints
`{"version":1,"file":...,"errors":N,"warnings":N,"diagnostics":[{"line":12,"severity":"error","rule":"duplicate-task","message":"..."}]}`.
`--format` takes `text` (default), `json` or `github`; `github` (only with
`--check`) prints GitHub Actions annotations for CI.

### Errors and exit codes

- A task's exit code is `made`'s exit code; `128+n` when killed by signal n.
- `1`: unknown task (stderr may add `did you mean "build"?`; the task list is on
  stdout); no, unreadable or refused Madefile; unsupported fence
  language; empty code block. Also `made --check` when it finds errors (or
  warnings, with `--strict`): then stdout still holds the report.
- `2`: usage error (bad flag or combination).
- `124`: `--timeout` stopped the task; stderr says `timed out after`. The value needs a
  unit (`30s`, `5m`, `1h30m`), and the flag goes before the task name.
- `126` / `127`: the task's interpreter is not executable / not on PATH.
- When `made` cannot list or check at all, the message is text on stderr and
  stdout is empty, even with `--json`. Parse stdout only when it is not empty.

## Trust model

A task runs arbitrary code as the user. Treat running a task like running a script.

- Only run tasks from a Madefile the user trusts. In an unfamiliar repository,
  read the task or run `made --dry-run <task>` first, and ask before running
  anything destructive (deploys, deletes, publishing).
- A Madefile found in a parent directory is refused unless it is owned by the user
  or root and neither it nor its directory is group- or world-writable. Never chmod, chown, or pass
  `-f <file>` to get past a refusal without the user's explicit OK.

- Variables in a `.env` file can run code too (`BASH_ENV`, `NODE_OPTIONS`). Pass
  `--env-file` only a file the user trusts, and don't print its values.

## Leave these to the user

- `made self-update` replaces the made binary with the latest release. Don't run it
  unless the user asks; `made self-update --dry-run` only shows what it would do.
  It is unrelated to the task `--dry-run` above. `made self-update` refuses a release
  whose signature does not verify, and one from v0.8.0 or older (unsigned) unless
  given `--allow-unsigned`; never add `--allow-unsigned` to get past a refusal
  without the user's explicit OK.
- `made completion <bash|zsh|fish>` prints a shell completion script for people.

Run `made --help` for the current syntax: the binary is the authority.
