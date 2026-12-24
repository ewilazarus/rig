# rig

Make any git worktree ready to work in, and clean up after it.

`git worktree add` gives you a bare checkout: no `.env`, no installed dependencies, no
database. `rig up` adds what's missing, and `rig down` removes what lives outside the
checkout. `rig` never creates or deletes worktrees, so it works with whatever does.

```console
$ git worktree add ../auth -b feat/auth && cd ../auth
$ rig up
  copied   config.local.yaml
  linked   .env
  setup    uv sync --frozen                      4.1s
ready

$ rig down
  teardown docker compose -p "rig-$RIG_ID" down  1.2s
torn down; the worktree is still here

$ cd - && git worktree remove ../auth
```

Your setup lives in your own config folder. Nothing is added to the repo.

## Install

Download the archive for your system from the
[latest release](https://github.com/ewilazarus/rig/releases/latest), unpack it, and put `rig`
in a folder on your `PATH`. With the GitHub CLI, on an Apple silicon Mac:

```sh
gh release download -R ewilazarus/rig -p 'rig_macos_arm64.tar.gz' -O - | tar -xz -C ~/.local/bin rig
```

The archives are `rig_<linux|macos>_<amd64|arm64>.tar.gz` and `rig_windows_<amd64|arm64>.zip`.
The programs aren't signed: if macOS blocks one you downloaded with a browser, run
`xattr -d com.apple.quarantine rig`. To build it yourself, run `go build` with Go 1.27.

`rig` needs git 2.31 or newer. R's installation manager is also called `rig`; the two can't
share a `PATH`.

**On Windows** you need [Git for Windows](https://gitforwindows.org), whose `sh` runs your
hooks, and [Developer Mode](https://learn.microsoft.com/windows/apps/get-started/enable-your-device-for-development)
if you use links, since Windows restricts symlinks otherwise.

## Quick start

```sh
cd ~/code/app
rig init     # creates ~/.config/rig/app/
rig edit     # opens its rig.toml
rig up       # works in the main checkout too
rig ls
```

| Command | What it does |
|---|---|
| `rig up` | Apply links and copies, then run setup hooks. Does nothing if ready; `--force` runs it again |
| `rig down` | Run teardown hooks. The worktree, links and copies stay |
| `rig status` | Show state, the last error, and fingerprints that changed since setup |
| `rig ls` | List this repo's worktrees; `--all` for every repo |
| `rig env` | Print the variables hooks see |
| `rig init`, `rig edit` | Create or open the config |
| `rig doctor` | Check the config and records; `--fix` repairs what it safely can |
| `rig cache` | Remember values between runs, from inside hook scripts |

`rig <command> --help` lists the flags. Commands take an optional path and default to the
current folder. `rig up -n` shows what would happen.

## Config

```
~/.config/rig/<repo>/       follows $XDG_CONFIG_HOME
├── rig.toml
├── assets/                 what links and copies point to
└── bin/                    hook scripts
```

A config belongs to the repo whose `origin` matches its `remote`, in SSH or HTTPS form. A
config without a `remote` belongs to the repo with the same name as its folder.

```toml
version = 1
remote  = "github.com/you/app"

[vars]
node-version = "22"              # RIG_VAR_NODE_VERSION

[[link]]                         # a symlink: editing it edits the original
source = "env.shared"
target = ".env"

[[copy]]                         # a file or folder of its own
source    = "config.local.yaml.tmpl"
target    = "config.local.yaml"
overwrite = false                # keep local edits when run again

[[fingerprint]]                  # RIG_FINGERPRINT_DEPS
name  = "deps"
files = ["uv.lock", "pyproject.toml"]

[[hooks.on_setup]]
commands = ["uv sync --frozen", "start_db"]

[[hooks.on_teardown]]
conditions = { if_branch_not_matches = "main" }
commands   = ["docker compose -p \"rig-$RIG_ID\" down -v"]
```

**Links and copies** are hidden from `git status`. Set `override = true` to replace a file
that git tracks; git is then told to ignore the change in this worktree. Without it, `rig`
refuses. Copying a folder adds to one that exists and doesn't delete other files in it.

**Templates** are sources ending in `.tmpl`, in Go's
[text/template](https://pkg.go.dev/text/template) language: `{{ .RIG_BRANCH }}`. An unknown
variable is an error.

**Hooks** run in order and stop at the first failure. A command naming a file in `bin/` runs
that script; anything else goes to your `$SHELL`. Output goes to a log, which `rig status`
points to; `--verbose` shows it live. Hooks can't ask questions, so commands that prompt for
a password fail. Setup hooks may run more than once and must cope with that.

**Conditions** are `if_branch_matches` and `if_branch_not_matches`, with `*`, `?` and
`[...]`. `*` also matches `/`. Use `--as <branch>` to pretend to be on another branch.

### Variables

| Variable | Value |
|---|---|
| `RIG_ID` | Short ID, unique to this worktree. Good for naming containers and databases |
| `RIG_BRANCH`, `RIG_BRANCH_SLUG`, `RIG_BRANCH_SNAKE` | Branch as is, as `feat-auth`, as `feat_auth`; empty on a detached HEAD |
| `RIG_WORKTREE` | This worktree |
| `RIG_REPO`, `RIG_REPO_DIR` | Name of the config folder; path of the main checkout or bare repo |
| `RIG_CONFIG_DIR`, `RIG_ASSETS_DIR`, `RIG_BIN_DIR`, `RIG_CACHE_DIR` | Folders |
| `RIG_VAR_*` | From `[vars]`, and from `--var key=value`, which wins |
| `RIG_FINGERPRINT_*` | From `[[fingerprint]]` |
| `RIG_EVENT` | `setup` or `teardown`, in hooks only |
| `RIG_GONE` | `1` if the worktree was already deleted, in teardown hooks only |

## Teardown

Teardown hooks see the branch, variables and fingerprints that **setup** saw, even if you
have switched branches since. If you delete a worktree without running `rig down`:

- with no teardown hooks for it, nothing is left to do, and `rig` forgets it
- otherwise `rig ls` shows `gone, teardown never ran`, and `rig down <old path>` still works.
  Its hooks then start in the main checkout and can't read the deleted files

`rig down --forget` drops the record when a teardown can never succeed.

## Skipping slow work

Scripts in `bin/` can remember things in a cache:

```sh
#!/bin/sh
set -e
rig cache exists "$RIG_FINGERPRINT_IMAGE" && exit 0
docker build -t app-dev .
rig cache set "$RIG_FINGERPRINT_IMAGE"
```

> [!WARNING]
> All worktrees share the cache. Use it for shared results such as a Docker image, never to
> skip something installed *inside* a worktree. If one worktree skips `uv sync` because
> another ran it, it ends up with no `.venv`.

## Calling rig from other tools

Run `rig up --if-configured` after a worktree is created and `rig down --if-configured`
before it is removed. `--if-configured` makes repos without a config a silent success.

- Exit codes: `0` success, `1` failure, `2` wrong usage, `75` another `rig` is already
  working on that worktree.
- `status`, `ls`, `env` and `doctor` take `--json`.
- To set up every new worktree automatically, put `exec rig up --if-configured` in the
  repo's `.git/hooks/post-checkout`.

## Coming from git-workspace

- `.workspace/` becomes `~/.config/rig/<repo>/`, and `manifest.toml` becomes `rig.toml`.
- Remove `base_branch`, `[prune]`, `on_attach` and `on_detach`, and `algorithm` and `length`
  from fingerprints. Unknown settings are errors.
- `GIT_WORKSPACE_*` becomes `RIG_*`, and `GIT_WORKSPACE_ROOT` becomes `RIG_REPO_DIR`.
- `.j2` templates become `.tmpl`: `{{ GIT_WORKSPACE_BRANCH }}` is now `{{ .RIG_BRANCH }}`.

## Development

```sh
go vet ./...
go test -race ./...
```

To release, push a tag: `git tag v1.2.3 && git push origin v1.2.3`. GitHub Actions tests it,
builds every archive and publishes them.

Set `RIG_LOG=debug` to see how a config was found.
