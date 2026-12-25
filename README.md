# envocabulary

[![CI](https://github.com/sreckoskocilic/envocabulary/actions/workflows/ci.yml/badge.svg)](https://github.com/sreckoskocilic/envocabulary/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/sreckoskocilic/envocabulary/branch/main/graph/badge.svg)](https://codecov.io/gh/sreckoskocilic/envocabulary)
[![Release](https://img.shields.io/github/v/release/sreckoskocilic/envocabulary)](https://github.com/sreckoskocilic/envocabulary/releases/latest)

Find out where every variable in your shell came from, and what in your shell config can be cleaned up. Read-only: it never edits your files.

Works with zsh and bash on macOS, Linux and FreeBSD.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/sreckoskocilic/envocabulary/main/install.sh | sh
```

The installer verifies the checksum (and the cosign signature if `cosign` is installed). `sh -s -- --version vX.Y.Z` pins a version, `--bin-dir DIR` picks the destination. Binaries and Linux packages are on the [releases page](https://github.com/sreckoskocilic/envocabulary/releases/latest); `go install github.com/sreckoskocilic/envocabulary/cmd/envocabulary@latest` also works.

## What to clean up: `report`

```sh
envocabulary report
```

**PATH**

| Action | Where | Line/Item | Note |
|---|---|---|---|
| replace | `~/.zshrc:9` | `export PATH="$HOME/bin:/opt/old/bin:$PATH"` | new line: `export PATH="$HOME/bin:$PATH"`<br>/opt/old/bin: does not exist; it can go if you no longer need it |

**MISSING FILES AND COMMANDS**

| Action | Where | Line/Item | Note |
|---|---|---|---|
| check | `~/.zprofile:2` | `export LDFLAGS="-L/usr/local/opt/icu4c/lib"` | /usr/local/opt/icu4c/lib does not exist |

In the terminal these are boxed tables sized to the window.

- `delete`: removing the whole line leaves the rest of your environment as it is
- `replace`: only part of the line is unused; the note has the new line to paste
- `check`: the files alone do not prove it is safe, you decide
- `skipped`: loads a third-party tool such as Oh My Zsh or nvm, or is a zsh `fpath=(...)` list; not checked, nothing to do

Values that look like secrets are shown as `[hidden]`; other values are printed, so read a report before sharing it.

Sections, shown only when they have findings: lines with no effect, PATH, defined more than once, missing files and commands, and not checked (what the tool could not verify, so a clean report is not mistaken for a complete one).

- `--html` writes the report as a page in the current directory
- `--demo` runs it on a built-in example config
- `--static` reads only the files and skips tracing a login shell

## Where a variable came from

    $ envocabulary explain --chain JAVA_HOME
    JAVA_HOME
      origin   shell-file
      primary  /Users/me/helpers.sh:3
      chain    /Users/me/.zshrc → /Users/me/helpers.sh
      writers
        /Users/me/.zshenv:8
        /Users/me/helpers.sh:3  (winner)  (via /Users/me/.zshrc)
      value    [hidden, use --values]

    $ envocabulary path PATH
    ## PATH
      /opt/homebrew/bin       /Users/me/.zprofile:6
      /usr/local/bin          /etc/zprofile:11
      /usr/bin                inherited

`scan` (the default) lists every variable grouped by origin: shell file, direnv, launchd, terminal, SSH or system. Variables set by `eval "$(brew shellenv)"` and similar point at the `eval` line.

## Commands

| Command | What it does |
|---|---|
| `report` | what to clean up, with what to do for each finding |
| `scan` | all variables in the current env, grouped by origin |
| `explain NAME` | every line that set one variable, and which one won |
| `path [VAR...]` | where each `PATH`-like entry came from; `--check` lists dead ones |
| `dedup` | duplicate definitions within and across files |
| `dangling` | sources and paths that no longer exist (exits 1 if any) |
| `lost` | definitions that exist only in backup files (`.zshrc.bak`, ...) |
| `inventory` | config files found and what they define |
| `catalog` | all config files in the order the shell reads them |
| `clean [--full] FILE` | commented-out code a file could lose; prints, never writes |

`envocabulary <command> -h` for flags. Exit codes: 0 ok, 1 error, findings from `dangling` / `path --check`, or a file `dangling` could not read, 2 usage error.

## Limits

- The file checks read the standard dotfiles in `$HOME` (`.zshenv`, `.zprofile`, `.zshrc`, `.zlogin`, `.zlogout`, `.bashrc`, `.bash_profile`, `.bash_login`, `.profile`) and their backup variants. Files you `source` are not read; the report lists them under "not checked".
- Config moved elsewhere with `$ZDOTDIR` (e.g. `~/.config/zsh`) is not read, and the report does not mention it: "Nothing to clean up" says nothing about those files.
- One assignment per line: `export EDITOR=vim VISUAL=vim` records `EDITOR` only.
- Paths built from variables other than `$HOME` cannot be checked statically.
- Not supported: fish, nu, csh/tcsh, PowerShell.
