# Installation

Requirements, supported platforms, every install method in detail, and shell
completion. [← Back to README](../README.md)

## Requirements

- Go ≥ 1.26 (only when installing with `go install`)
- The interpreter for each fence language you use available on `PATH` (`bash`,
  `python3` (or `python` for `python` fences), `node`, …)

## Platform compatibility

**macOS and Linux** are fully supported. Release binaries (and the Homebrew cask)
are built for `darwin` and `linux` on `amd64` and `arm64`.

**Windows** is best-effort; see below. Under WSL, `made` is a Linux program: use the
Linux release and everything on this page applies.

### Windows (best-effort)

Best-effort means `made` is kept building and passing its tests on Windows, but no
release binaries are published and a cancelled task's processes are not torn down as
on macOS and Linux.

- **Install with `go install`** (see [below](#installing)). CI builds `windows/amd64`
  and runs the whole test suite on a Windows runner.
- **No release archive.** There is no Windows download on the releases page, so
  `install.sh`, Homebrew and proto do not install it, and there is no Scoop or
  winget package. `made self-update` exits with `3` and prints the `go install`
  command to update with instead.
- **Interpreters** are looked up on `PATH` with `PATHEXT` (see
  [Languages](languages.md)). Scripts run as written: a `bash` fence needs a Windows
  `bash`, such as Git Bash's. Put its `bin` directory before `C:\Windows\System32`
  on `PATH`, because the `bash.exe` there is the WSL launcher.
- **Cancelling a task kills the interpreter only.** Windows has no process groups, so
  on Ctrl-C, Ctrl-Break, a closed console window or when `--timeout` runs out, `made`
  kills the interpreter at once, with no grace period. It does not track the processes the script started.
  Those attached to the same console receive the console's Ctrl-C themselves and
  usually exit. Ones that ignore it, or that run detached or without a console,
  keep running. So do all of the task's processes if `made` itself is killed. With Git
  Bash, the `bash.exe` that `made` starts may run the script in a second `bash`, so the
  script itself may keep running too, for example after a timeout. Have
  scripts wait for and stop their own children, or stop a leftover tree with
  `taskkill /T /F /PID <pid>`.
- **Ctrl-C exits with `130`**, also when it ends the task before `made` sees it: a task
  that ends with Windows' status for Ctrl-C (`STATUS_CONTROL_C_EXIT`, `0xC000013A`) makes
  `made` exit with `130`. A task that handles Ctrl-C and exits before `made` sees it keeps
  its own exit code.
- **No ownership check.** A Madefile found in a parent directory is used without the
  owner and permission check of the [trust model](../SECURITY.md#trust-model).

## Installing

**Homebrew**

```sh
brew install Tarektouati/tap/made
```

The binary is unsigned, so the cask strips the macOS Gatekeeper quarantine
attribute on install; otherwise the first run would be blocked.

**curl**

```sh
curl -fsSL https://raw.githubusercontent.com/Tarektouati/made/main/install.sh | sh
```

Installs the latest release for macOS or Linux (`amd64`/`arm64`) into
`/usr/local/bin` after verifying its checksum (and its signature, when `minisign` is
installed), using `sudo` when that directory is not
writable. If `sudo` is missing or fails (for example with no terminal to prompt on),
it installs into `~/.local/bin` instead. Set `MADE_VERSION` to pin a release
(`v0.10.0`, `0.10.0`, or `latest`) and `MADE_INSTALL_DIR` to change the target
directory; give it as an absolute path (`$HOME/bin`, not a quoted `~/bin`):

```sh
curl -fsSL https://raw.githubusercontent.com/Tarektouati/made/main/install.sh | MADE_VERSION=v0.10.0 MADE_INSTALL_DIR="$HOME/bin" sh
```

The script downloads only over HTTPS with TLS 1.2 or later and refuses a redirect to
anything else, so it needs curl 7.34 or later. It ignores `~/.curlrc`, so a setting
there (such as `insecure`) cannot weaken the download. Behind a TLS-inspecting proxy,
point curl at your CA bundle with `CURL_CA_BUNDLE`, exported so both the download of
the script and the script itself use it:

```sh
export CURL_CA_BUNDLE=/path/to/ca.pem
curl -fsSL https://raw.githubusercontent.com/Tarektouati/made/main/install.sh | sh
```

The checksum is downloaded from the same GitHub release as the archive, so on its own
it catches a corrupted download but not a tampered release. When
[minisign](https://jedisct1.github.io/minisign/) is on `PATH`, the script also checks
`checksums.txt` against its signature by the made release key, as `made self-update`
does (see [Verifying a release](#verifying-a-release)); without it, it says so and
checks the checksum only. Set `MADE_VERIFY=require` to make a missing `minisign`, or
a release from before signing (`v0.8.0` or older), an error instead:

```sh
curl -fsSL https://raw.githubusercontent.com/Tarektouati/made/main/install.sh | MADE_VERIFY=require sh
```

**go install**

```sh
go install github.com/Tarektouati/made@latest
```

This is the way to install `made` on [Windows](#windows-best-effort).

## Updating

```sh
made self-update            # install the latest release
made self-update v0.6.0     # install a specific release, older ones included
made self-update --dry-run  # show what would happen, change nothing
made self-update --allow-unsigned v0.8.0  # a release from before signing (v0.8.0 or older)
```

`made self-update` updates a binary installed with `install.sh` or copied from a
release archive. It works like `install.sh`:

1. It reads the latest release tag from where the `releases/latest` page on
   github.com redirects to, without following the redirect (no API token, no rate
   limit), unless you name a version.
2. If `made` is already that release, it prints `made: v0.7.0 is the latest version`
   and exits with `0`. It never installs an older release than the one running
   unless you name it.
3. It downloads `checksums.txt` and `checksums.txt.minisig` from that release and
   checks the signature with the made release key built into the binary, and that the
   signed trusted comment is `made <version> checksums.txt`, so a signature of another
   release does not pass. Only then does it download
   `made_<version>_<os>_<arch>.tar.gz` and check its SHA-256 against `checksums.txt`.
4. It writes the new binary next to the old one, runs it with `--version` (it must
   report the expected version), and only then renames it over the old one. The
   rename is atomic, so `made` is always either the old or the new binary, and on
   any failure the old one is left in place.

If `made` is a symlink, the file it points to is replaced and the link is kept.

A signature that is missing or does not verify fails the update (exit code `1`), with
a hint that the release may have been tampered with; nothing is replaced. Releases
`v0.8.0` and older were published before signing: `made self-update` refuses them
unless you pass `--allow-unsigned`, which checks the checksum only and prints a
warning. `--allow-unsigned` never skips the check of a later release. A `made` of
`v0.8.0` or older does not know about signatures, so its update to the first signed
release checks the checksum only; every update after that is verified. To verify that
first step too, check the release by hand (see
[Verifying a release](#verifying-a-release)) or reinstall with `install.sh` with
`minisign` installed.

Installs that another tool owns are not replaced, because that would break the
tool's bookkeeping. `made self-update` prints the command to use and exits with `3`:

| Install | Detected by | Command |
|---|---|---|
| Homebrew | the binary is under a Homebrew `Cellar` or `Caskroom` directory | `brew upgrade Tarektouati/tap/made` |
| `go install` | the binary is in `GOBIN` or `GOPATH/bin` (from the environment; `GOPATH` defaults to `~/go`), or was built from the module without the release version stamp | `go install github.com/Tarektouati/made@latest` |
| Development build | the version is `dev`, a pre-release or a pseudo-version such as `v0.6.1-0.20260101000000-abcdef123456` | `go install github.com/Tarektouati/made@latest` |
| [Windows](#windows-best-effort) (and other platforms without a release archive) | the platform | `go install github.com/Tarektouati/made@latest` |

If the binary's directory is not writable (for example `/usr/local/bin`), it fails
with exit code `4` before downloading anything, and suggests `sudo made self-update`
or re-running `install.sh`; it never installs somewhere else. Other failures
(download, signature, checksum, extraction, the new binary not running) exit with `1`. See the [exit codes](cli.md#subcommands).

The only network requests are plain HTTPS GETs to github.com (and the release
download host it redirects to): the `releases/latest` redirect, `checksums.txt`, its
signature `checksums.txt.minisig` and the archive, as `install.sh` makes. Nothing else is sent. A redirect from HTTPS to
plain HTTP is refused. The `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` environment
variables are honoured.

Shell completion offers `self-update` and its `--dry-run` and `--allow-unsigned` flags.

### New-version notice

`made` tells you when a newer release is out, at most once a day, with one line on
stderr after listing or running tasks:

```
made: v0.7.0 is available (you have v0.6.0); run made self-update
```

The command is the one for your install: `made self-update`,
`brew upgrade Tarektouati/tap/made`, or `go install github.com/Tarektouati/made@latest`.
The notice never changes stdout or the exit code and never delays a task: `made`
shows it from a small cache and refreshes the cache in the background, at most once a
day (once an hour while checks are cut short by `made` exiting), without waiting for
the answer. It stays quiet in CI, when output is piped or
redirected, offline, for development builds, and for the commands scripts and tab
completion use; see [New-version notice](cli.md#new-version-notice).

To turn it off, set `MADE_NO_UPDATE_CHECK=1` (or `NO_UPDATE_NOTIFIER=1`) in your
shell profile.

**Privacy.** The check is one plain HTTPS GET to
`https://github.com/Tarektouati/made/releases/latest`, the same request `install.sh`
makes, with a one-second timeout. No telemetry, no identifiers, and nothing about
your version, system or tasks is sent beyond what any HTTP request carries (your IP
address and Go's default `User-Agent`). The answer is kept in
`made/update-check.json` in your user cache directory.

## Verifying a release

Every release after `v0.8.0` publishes, next to the archives and `checksums.txt`:

- `checksums.txt.minisig`: a [minisign](https://jedisct1.github.io/minisign/)
  signature of `checksums.txt` by the made release key, with the trusted comment
  `made <tag> checksums.txt`;
- a [GitHub build provenance attestation](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations)
  for each archive, signed with Sigstore for the release workflow run;
- `<archive>.sbom.json`: an SPDX JSON software bill of materials for each archive.

`made self-update` checks the signature itself, and `install.sh` does when `minisign`
is installed. To check a release by hand, take the public key (`MINISIGN_PUBKEY`) from
`install.sh` at the release's tag:

```sh
tag=v0.10.0
key=$(curl -fsSL "https://raw.githubusercontent.com/Tarektouati/made/$tag/install.sh" | sed -n 's/^MINISIGN_PUBKEY="\(.*\)"$/\1/p')
base=https://github.com/Tarektouati/made/releases/download/$tag
curl -fsSLO "$base/checksums.txt" -O "$base/checksums.txt.minisig" -O "$base/made_${tag#v}_linux_amd64.tar.gz"
minisign -V -P "$key" -m checksums.txt          # prints: Trusted comment: made v0.10.0 checksums.txt
sha256sum --ignore-missing -c checksums.txt     # macOS: shasum -a 256 --ignore-missing -c checksums.txt
```

Check that the trusted comment names the release you downloaded: a valid signature of
another release's `checksums.txt` verifies too. With the GitHub CLI, the attestation
shows that the archive was built by `release.yml` in this repository from that tag,
without a key to fetch:

```sh
gh attestation verify made_0.10.0_linux_amd64.tar.gz --repo Tarektouati/made \
  --signer-workflow Tarektouati/made/.github/workflows/release.yml --source-ref refs/tags/v0.10.0
```

Releases `v0.8.0` and older have none of these; only their checksum can be checked.
If a check fails, don't install the release, and report it as described in
[SECURITY.md](../SECURITY.md).

## Shell completion

`made <TAB>` completes task names (with their descriptions in zsh and fish) from the
task file `made` would use, including one given with `-f`. `made -f <TAB>` completes
file names, and `made completion <TAB>` completes shell names. Homebrew installs the
completions for bash, zsh, and fish automatically. Otherwise, load the script that
`made completion <shell>` prints:

| Shell | Setup |
|---|---|
| bash | add `eval "$(made completion bash)"` to `~/.bashrc` |
| zsh | add `eval "$(made completion zsh)"` to `~/.zshrc`, after `compinit`; or save it as `_made` in a directory on `$fpath` |
| fish | run `made completion fish > ~/.config/fish/completions/made.fish` once |

Release archives also include the scripts, in `completions/`.

`made --skill` is offered too; it prints an agent skill rather than completing
anything (see [`made --skill`](cli.md#made---skill)).

For the `-f` value, bash and zsh remove its quoting and expand a leading `~`, `$NAME`
or `${NAME}` (not inside single quotes); fish 4 expands it the way fish would for a
run, and older fish removes its quoting and expands only a leading `~`. Completion
never runs a command substitution such as `$(...)` from the command line. A variable
with the same name as a local of the shell's completion system may not expand: in
zsh, for example, `$name`, `$line`, `$i` or `$REPLY`.

All three shells insert a task name quoted, so a name with spaces, quotes or `$(...)`
is one literal word on the command line and never runs anything. bash escapes it
(`with\ space`), or quotes it to match a quote you opened (`'with space'`). The part
you typed may be quoted or escaped too: `with\ s`, `'with s`, `"with s` and `ns\:t`
all complete. The bash script also works in a shell running with `set -e` or `set -u`,
from bash 3.2 on.

To get task names, the scripts run `made [-f file] --list-names`, which prints one
`name<TAB>description` line per task with no header, leaving out tasks with an empty
name. The flag is meant for the scripts and is not shown in `made --help`. It only
reads a regular file, so completing after `-f` on a pipe or `/dev/stdin` fails at
once instead of waiting.
