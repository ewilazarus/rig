<p align="center">
  <img src=".github/banner.png" alt="Three ships at sunset: a bare hull labelled git worktree add, one with masts and ropes labelled rig up, and one under full sail labelled ready" width="100%">
</p>

<p align="center">
  <b>Make any git worktree ready to work in, and clean up after it.</b>
</p>

<p align="center">
  <a href="https://github.com/ewilazarus/rig/actions/workflows/ci.yml"><img src="https://github.com/ewilazarus/rig/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
</p>

`git worktree add` gives you a bare hull: no `.env`, no dependencies, no database.
**`rig up`** fits it out. **`rig down`** cleans up what lives outside it.

```console
$ git worktree add ../auth -b feat/auth && cd ../auth
$ rig up
  copied   config.local.yaml
  linked   .env
  setup    uv sync --frozen                      4.1s
ready
```

- ⚓ **Works with any worktree**, made by hand or by a tool. `rig` never creates or deletes one.
- 🔒 **Yours alone.** Your setup lives in `~/.config/rig`, and nothing is added to the repo.
- 🧭 **Knows where things stand.** See what's ready, what failed, and what was never cleaned up.

## Install

On macOS or Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/ewilazarus/rig/main/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/ewilazarus/rig/main/install.ps1 | iex
```

<details>
<summary><b>Requirements, manual downloads and troubleshooting</b></summary>
<br>

The scripts check the download before installing it. Run the same line again to update.

- [`install.sh`](install.sh) puts `rig` in `~/.local/bin`
- [`install.ps1`](install.ps1) puts it in `%LOCALAPPDATA%\Programs\rig` and adds that folder to
  your `PATH`, unless you set `RIG_NO_MODIFY_PATH=1`

To use another folder, set `RIG_INSTALL_DIR`:

```sh
curl -fsSL https://raw.githubusercontent.com/ewilazarus/rig/main/install.sh | RIG_INSTALL_DIR=~/bin sh
```

You can also download an archive yourself from the
[latest release](https://github.com/ewilazarus/rig/releases/latest):

| System | Archive |
|---|---|
| Linux | `rig_linux_amd64.tar.gz`, `rig_linux_arm64.tar.gz` |
| macOS | `rig_macos_arm64.tar.gz` (Apple silicon), `rig_macos_amd64.tar.gz` (Intel) |
| Windows | `rig_windows_amd64.zip`, `rig_windows_arm64.zip` |

- `rig` needs git 2.31 or newer.
- **Windows** also needs [Git for Windows](https://gitforwindows.org), whose `sh` runs your
  hooks. If you use links, turn on
  [Developer Mode](https://learn.microsoft.com/windows/apps/get-started/enable-your-device-for-development),
  since Windows restricts symlinks otherwise.
- **macOS blocks it?** The programs aren't signed. After downloading one with a browser, run
  `xattr -d com.apple.quarantine rig`.
- **Another `rig`?** R's installation manager has the same name. The two can't share a `PATH`.
- **From source:** run `go build` with Go 1.27.

</details>

## Quick start

```sh
cd ~/code/app
rig init     # create a config for this repo
rig edit     # say what a worktree needs
rig up       # make this one ready
```

A small config goes a long way:

```toml
version = 1

[[link]]
source = "env.shared"            # from the config's assets/ folder
target = ".env"

[[hooks.on_setup]]
commands = ["uv sync --frozen"]
```

## Commands

| Command | What it does |
|---|---|
| `rig up` | Make a worktree ready. Does nothing if it already is |
| `rig down` | Run teardown hooks. The worktree itself stays |
| `rig ls` | List this repo's worktrees and their state |
| `rig status` | Show one worktree in detail, including the last error |
| `rig doctor` | Find problems in your config, and fix the safe ones with `--fix` |

<details>
<summary><b>More commands and useful flags</b></summary>
<br>

| Command | What it does |
|---|---|
| `rig init`, `rig edit` | Create or open the repo's config |
| `rig env` | Print the variables hooks see |
| `rig cache` | Remember values between runs, from inside hook scripts |
| `rig up --force` | Run setup again on a worktree that is ready |
| `rig up -n` | Show what would happen, without doing it |
| `rig up -v key=value` | Pass a variable to hooks and templates |
| `rig up --verbose` | Show hook output as it happens |
| `rig ls --all` | List the worktrees of every repo |
| `rig down --forget` | Drop the record without running hooks |

Commands take an optional path and default to the current folder. `rig <command> --help`
lists every flag.

</details>

## Learn more

<details>
<summary><b>Config reference</b></summary>
<br>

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

</details>

<details>
<summary><b>Links, copies and templates</b></summary>
<br>

A **link** is a symlink, so editing it edits the original. A **copy** is a file or folder of the
worktree's own. Both are hidden from `git status`.

- **Tracked files:** `rig` refuses to replace a file that git tracks unless you set
  `override = true`. Git is then told to ignore the change in this worktree.
- **Local edits:** `rig up --force` replaces copies. Set `overwrite = false` to keep yours.
- **Folders:** copying a folder adds to one that exists and doesn't delete other files in it.

A copy whose source ends in `.tmpl` is rendered first, with Go's
[text/template](https://pkg.go.dev/text/template) language. An unknown variable is an error.

```
# assets/config.local.yaml.tmpl
branch: {{ .RIG_BRANCH }}
database: app_{{ .RIG_ID }}
```

</details>

<details>
<summary><b>Hooks and conditions</b></summary>
<br>

Hooks run in order and stop at the first failure. A command naming a file in `bin/` runs that
script; anything else goes to your `$SHELL`, or to `sh` on Windows.

- **Setup hooks may run more than once**, after a failure or with `--force`, and must cope with that.
- **Output goes to a log**, which `rig status` points to. `--verbose` shows it live.
- **Hooks can't ask questions**, so a command that prompts for a password fails.

Conditions limit a group of commands to some branches. In patterns, `*` also matches `/`.

```toml
[[hooks.on_setup]]
conditions = { if_branch_matches = "feat/*", if_branch_not_matches = "*/wip" }
commands   = ["start_db"]
```

`--as <branch>` evaluates conditions as if you were on another branch.

</details>

<details>
<summary><b>Variables</b></summary>
<br>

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

</details>

<details>
<summary><b>Teardown, and worktrees deleted without it</b></summary>
<br>

Teardown hooks see the branch, variables and fingerprints that **setup** saw, even if you have
switched branches since.

If you delete a worktree without running `rig down`:

- **with no teardown hooks for it**, nothing is left to do, and `rig` forgets it
- **otherwise** `rig ls` shows `gone, teardown never ran`, and `rig down <old path>` still
  works. Its hooks then start in the main checkout and can't read the deleted files

`rig down --forget` drops the record when a teardown can never succeed.

</details>

<details>
<summary><b>Skipping slow work with the cache</b></summary>
<br>

Scripts in `bin/` can remember things in a cache:

```sh
#!/bin/sh
set -e
rig cache exists "$RIG_FINGERPRINT_IMAGE" && exit 0
docker build -t app-dev .
rig cache set "$RIG_FINGERPRINT_IMAGE"
```

**Careful:** all worktrees share the cache. Use it for shared results such as a Docker image,
never to skip something installed *inside* a worktree. If one worktree skips `uv sync` because
another ran it, it ends up with no `.venv`.

</details>

<details>
<summary><b>Calling rig from other tools</b></summary>
<br>

Run `rig up --if-configured` after a worktree is created and `rig down --if-configured`
before it is removed. `--if-configured` makes repos without a config a silent success.

- Exit codes: `0` success, `1` failure, `2` wrong usage, `75` another `rig` is already
  working on that worktree.
- `status`, `ls`, `env` and `doctor` take `--json`.
- To set up every new worktree automatically, put `exec rig up --if-configured` in the
  repo's `.git/hooks/post-checkout`.

</details>

<details>
<summary><b>Coming from git-workspace</b></summary>
<br>

- `.workspace/` becomes `~/.config/rig/<repo>/`, and `manifest.toml` becomes `rig.toml`.
- Remove `base_branch`, `[prune]`, `on_attach` and `on_detach`, and `algorithm` and `length`
  from fingerprints. Unknown settings are errors.
- `GIT_WORKSPACE_*` becomes `RIG_*`, and `GIT_WORKSPACE_ROOT` becomes `RIG_REPO_DIR`.
- `.j2` templates become `.tmpl`: `{{ GIT_WORKSPACE_BRANCH }}` is now `{{ .RIG_BRANCH }}`.

</details>

<details>
<summary><b>Development</b></summary>
<br>

```sh
go vet ./...
go test -race ./...
```

Set `RIG_LOG=debug` to see how a config was found.

To release, push a tag: `git tag v1.2.3 && git push origin v1.2.3`. GitHub Actions tests it,
builds every archive and publishes them.

</details>

## License

[MIT](LICENSE)
