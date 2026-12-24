# rig: design

Status: approved 2026-12-24.

Items marked **[call]** were not discussed beforehand; they were approved with the rest of the document.

## Intent

`rig` makes any git worktree ready to work in, and cleans up after it.

It succeeds `git-workspace`, which also created and deleted worktrees. Tools such as
Orca and Herdr now do that, and plain `git worktree` does it well enough by hand. What
they lack is the part worth keeping: applying personal files and setup steps to a new
checkout, knowing whether that worked, and undoing what lives outside the checkout.

The main user is a person at a prompt who creates worktrees by hand and then runs `rig`.
A tool that calls `rig` does the same thing from a script and gets no special treatment.

```
$ git worktree add ../auth -b feat/auth && cd ../auth
$ rig up
  linked   .env
  copied   config.local.yaml
  setup    uv sync --frozen                     4.1s
ready

$ rig down
  teardown docker compose down                  1.2s
torn down; the worktree is still here

$ cd - && git worktree remove ../auth
```

## Goals

- One command makes a worktree ready, however it was created.
- It works with any clone, bare or ordinary, and adds no files to version control.
- Setup is personal: it lives in the user's config directory and can be versioned there.
- State is visible: ready, failed, or gone without teardown.
- A failed or interrupted setup can be retried with the same command.
- It is one static binary, written in idiomatic Go with as few dependencies as possible.

## Non-goals

- Creating, deleting, moving or pruning worktrees or branches.
- Integrations with, or knowledge of, Orca, Herdr or any other tool.
- Attach and detach hooks, or any notion of a session.
- Wrapping `docker compose`; hooks can call it.
- Reading `git-workspace` configs or `.j2` templates.
- Windows.

**It has failed if** it needs a special clone layout, silently skips a teardown that
matters, or overwrites a tracked file without being told to.

## Approaches considered

| Approach | Trade-off |
|---|---|
| Faithful port: same manifest, Jinja templates | Configs move unchanged, but it inherits old baggage and depends on a Go Jinja library matching Python |
| **Same ideas, Go-native (chosen)** | Few dependencies and a smaller surface; the few existing configs need a manual edit |
| Stateless: `up` always reapplies | Least code, but it can't report readiness or notice a forgotten teardown |

The second was chosen because recorded state is the point of the tool, and few existing
workspaces configure anything beyond the defaults.

## Command line

```
Make any git worktree ready to work in, and clean up after it.

rig never creates or deletes worktrees.

Usage:
  rig <command> [path] [flags]        path defaults to the current worktree

Lifecycle:
  up          Apply links and copies, then run setup hooks (no-op if ready)
  down        Run teardown hooks; leaves the worktree on disk

Inspect:
  status      Show one worktree's state, last error and changed fingerprints
  ls          List this repo's worktrees and their state (--all for every repo)
  env         Print the RIG_* variables that hooks and templates see

Configure:
  init        Create a config for this repo
  edit        Open this repo's config in $EDITOR
  doctor      Check config and recorded state (--fix to repair)

For use inside hooks:
  cache       get, set or check values that persist between runs

Flags:
  -C, --config <dir>   Use this config instead of the matched one
  -q, --quiet          Only print errors
  -h, --help
      --version
```

| Command | Flags |
|---|---|
| `up` | `-f/--force`, `-v/--var key=value` (repeatable), `--as <branch>`, `-n/--dry-run`, `--if-configured`, `--verbose` **[call]** |
| `down` | `-v/--var`, `--as`, `-n/--dry-run`, `--if-configured`, `--verbose` **[call]**, `--forget` **[call]** |
| `status`, `ls`, `env`, `doctor` | `--json`; `ls` also takes `--all`, `doctor` also takes `--fix` |
| `init` | `--name <dir>` **[call]** |
| `cache` | subcommands `get <key>`, `set <key> [value]`, `exists <key>` |

- `--json` belongs only to the commands that produce data, not to every command. **[call]**
- `down --forget` drops the record without running hooks. It is the way out when a
  teardown can never succeed. **[call]**
- Data goes to stdout; progress and errors go to stderr.
- Exit codes: `0` success, `1` failure, `2` usage error, `75` another `rig` is working on
  this worktree. `cache get` and `cache exists` exit `1` for a missing key.

## Files on disk

```
$XDG_CONFIG_HOME/rig/<repo>/       the user's; suitable for versioning
├── rig.toml
├── assets/                        sources for links and copies
└── bin/                           hook scripts
$XDG_STATE_HOME/rig/
├── worktrees/<id>.json            one record per worktree, mode 0600
├── locks/<id>.lock
└── logs/<id>.log                  hook output from the latest run
$XDG_CACHE_HOME/rig/<repo>/        written by `rig cache`
<worktree's own git dir>/rig-id    ties a checkout to its record
```

The fallbacks are `~/.config`, `~/.local/state` and `~/.cache`, on macOS too. Don't use
`os.UserConfigDir`, which returns `~/Library/Application Support` there.

### Matching a repo to its config

1. `--config`, if given.
2. The one config whose `remote` equals the repo's `origin`. URLs are normalised to
   `host/path`, so SSH and HTTPS forms match.
3. The directory named after the repo, if its config sets no `remote`. The name is the
   last segment of the `origin` URL without `.git`, or else the main checkout's directory
   name.

Two configs claiming the same remote is an error. `rig init` records `remote` when there
is an `origin`. If the directory is already taken by another repo, it asks for `--name`.

With no match, commands that need a config fail with `no config for this repo; run rig
init`. `--if-configured` turns that into a quiet exit 0, for scripts that run everywhere.

## Config

```toml
version = 1
remote  = "github.com/you/app"

[vars]
node-version = "22"              # RIG_VAR_NODE_VERSION

[[link]]
source = "env.shared"
target = ".env"

[[copy]]
source    = "config.local.yaml.tmpl"
target    = "config.local.yaml"
overwrite = false                # keep local edits; default true

[[fingerprint]]
name  = "deps"                   # RIG_FINGERPRINT_DEPS
files = ["uv.lock", "pyproject.toml"]

[[hooks.on_setup]]
commands = ["uv sync --frozen", "start_db"]

[[hooks.on_teardown]]
conditions = { if_branch_not_matches = "main" }
commands   = ["docker compose -p \"rig-$RIG_ID\" down -v"]
```

- Invalid TOML, unknown keys and unsupported versions are hard errors. `git-workspace`
  fell back to defaults, which could silently drop a teardown. **[call]**
- Branch globs support `*`, `?` and `[...]`, and `*` matches `/`, as before. Go's
  `path.Match` doesn't cross `/`, so this needs a small matcher of its own.
- Fingerprints are always the first 12 hex characters of a SHA-256. The `algorithm` and
  `length` settings are dropped. **[call]** File names and contents are length-prefixed
  when hashed, and a missing file is distinct from any file's contents.

## Links, copies and templates

- `source` is relative to `assets/`, `target` to the worktree. Neither may escape its root.
- **Links** are symlinks. A correct link is left alone. Any other existing target is an
  error.
- **Copies** may be files or directories. `overwrite = false` leaves an existing target
  alone. Copying over a symlink is an error.
- **Tracked files** are never replaced unless the entry sets `override = true`, which
  marks the file `--skip-worktree` first. For copies this is stricter than before. **[call]**
- **Ignoring.** Other targets go in a `rig` block in the shared `.git/info/exclude`,
  anchored with a leading `/`. Lines outside the block are preserved.
- **Templates** are sources ending in `.tmpl`, rendered with `text/template` and only the
  `RIG_*` variables: `{{ .RIG_BRANCH }}`. An unknown variable is an error rather than being
  left in the output. **[call]** In a directory copy the suffix is stripped; for a single
  file, `target` is used as written.

All config and templates are checked before anything is written.

## Hooks

Matching groups run in file order and stop at the first failure. An entry naming a file in
`bin/` is executed directly. Anything else runs through `$SHELL -c`, falling back to `sh`.
Hooks start in the worktree with the caller's environment plus:

| Variable | Value |
|---|---|
| `RIG_ID` | Short unique ID for this worktree; safe in container and database names **[call]** |
| `RIG_BRANCH`, `RIG_BRANCH_SLUG`, `RIG_BRANCH_SNAKE` | Branch name and two safe forms |
| `RIG_WORKTREE` | Path of this worktree |
| `RIG_REPO`, `RIG_REPO_DIR` | Config directory name; main checkout, or the bare repo |
| `RIG_CONFIG_DIR`, `RIG_ASSETS_DIR`, `RIG_BIN_DIR`, `RIG_CACHE_DIR` | Paths |
| `RIG_EVENT` | `setup` or `teardown` (hooks only) |
| `RIG_VAR_*`, `RIG_FINGERPRINT_*` | From config and `--var` |

- `--var` overrides `[vars]`. `--as` affects conditions only, never `RIG_BRANCH`.
- On a detached HEAD the branch variables are empty, `if_branch_matches` is false and
  `if_branch_not_matches` is true. `RIG_ID` is always set.
- The terminal shows one line per hook with its duration, and full output goes to the log.
  A failure prints the last 20 lines and the log path. `--verbose` streams everything.
  Hooks get no stdin. **[call]**
- Ctrl-C stops the hook's whole process group and records a failure.

### Cache

Each script in `bin/` gets its own namespace in the repo's cache. `rig cache` fails outside
one, as it does today. The cache is **shared by all worktrees**, so it suits shared results
such as a built Docker image. It must not be used to skip something installed *inside* a
worktree: a second worktree would skip `uv sync` and have no `.venv`. The README says so.

## State

| State | Meaning |
|---|---|
| `not set up` | No record |
| `setting up` | A live `rig` holds the lock |
| `ready` | Setup finished |
| `setup failed` | Setup failed, or was interrupted (recorded as in progress, but nobody holds the lock) |
| `teardown failed` | A teardown hook failed |
| `gone, teardown never ran` | The checkout was deleted and matching teardown hooks exist |

A record holds the ID, worktree path, repo path, config directory, state, last error,
timestamps, and the inputs setup used: branch, `--as`, runtime variables and fingerprints.
Runtime variables may be secrets, hence mode 0600.

### Identity

A path alone can't identify a worktree: delete one, create another at the same path, and the
old record would call it ready. So `rig up` writes a random ID to `rig-id` in the worktree's
own git directory. Git deletes that along with the worktree, and `git worktree move` keeps
it. A record is live only if its ID is found there. **[call]**

### `up`

1. Find the worktree and config; create the ID if missing; take the lock without waiting.
2. If `ready` and not `--force`, say so and stop.
3. If another branch's worktree used this path and still needs teardown, stop and suggest
   `rig down`. For the same branch, replace the old record and carry on. **[call]**
4. Save the inputs as in progress, apply copies and links, run setup hooks, record the result.

`--force` repeats everything, including replacing copies unless `overwrite = false`.
Setup hooks must tolerate being run again.

### `down`

Teardown sees the values **setup** saw, even if the branch has since been switched, so names
derived from them still match. `RIG_WORKTREE` follows a move, and flags given to `down`
win. **[call]** It uses the current config's hooks.

On success the record is deleted, while links and copies stay. It also runs after a failed
setup, which may have created things. With no record it reports nothing to do and exits 0.

### Forgotten teardown

When a checkout is gone:

- **No teardown hooks match:** the next command that reads state drops the record silently.
- **Some do:** `rig ls` shows it, and `rig down <old path>` runs them from the main checkout,
  or the config directory if that is gone too. `RIG_GONE=1` is set **[call]**. Hooks that
  need the worktree's files will fail, and `rig` reports that.

If the config can't be read, the record is kept.

## `doctor`

Errors: unreadable or invalid config, missing sources, escaping or clashing targets, template
errors, variables or fingerprints whose names collide. Warnings: non-executable scripts,
unreferenced assets and scripts, empty hook groups, records whose repo no longer exists.

`--fix` makes scripts executable and drops records with nothing left to tear down. It never
deletes the user's files. Any remaining error exits 1.

## Implementation

**Go 1.27**, the latest stable series (1.27.5 as of 2026-12-24). Module
`github.com/ewilazarus/rig`, with `main` at the root so `go install` works.

Direct dependencies, both of which bring no others into the binary:

| Module | Why |
|---|---|
| `github.com/alecthomas/kong` | CLI parsing and grouped help. Cobra is better known and generates shell completions, but also brings in `pflag`. **[call]** |
| `github.com/BurntSushi/toml` | The standard library has no TOML parser. The alternative is JSON config, which has no comments and is unpleasant to write by hand. **[call]** |

Everything else is standard library: `os/exec` for git and hooks, `text/template`, `log/slog`
(enabled by `RIG_LOG=debug`), `encoding/json`, `syscall.Flock`, and `os.Root` to keep targets
and cache keys inside their directories. Adding a dependency requires changing this document.

```
main.go
internal/
├── cli/        commands, flags, output
├── config/     locating, parsing, validating
├── git/        the few git commands rig needs
├── asset/      links, copies, templates, exclude block
├── hook/       conditions, environment, execution
├── state/      records, identity, locks
└── lifecycle/  up and down, composed from the above
```

- Concrete types by default. An interface appears only where a consumer needs one; there is
  no provider or backend layer.
- `context.Context` runs from `main` to every subprocess. No package-level mutable state.
- Errors are wrapped with `%w` and matched with `errors.Is` or `errors.As`. Only `cli` prints
  or chooses exit codes.
- Records are written to a temporary file and renamed.

### Testing

Standard `testing` only: table-driven unit tests, and end-to-end tests that run the real
binary against real git repositories in `t.TempDir()` with isolated XDG directories. These
must be covered:

- bare and ordinary clones, linked worktrees, the main checkout, detached HEAD
- a path reused after deletion, `git worktree move`, a branch switched before `down`
- interrupted setup, failed setup then retry, two `rig up` at once
- a forgotten teardown, with and without matching hooks
- a tracked target without `override`; paths with spaces

CI runs `gofmt`, `go vet` and `go test -race` on macOS and Linux.

## Left to the builder

Exact wording and colour (honouring `NO_COLOR`), JSON field names, the `rig init` starter
file, release packaging, and function-level structure.

## Known risks

- R's installation manager also uses the command name `rig`. The two can't share a `PATH`.
- Go isn't on the `PATH` of the machine this was written on, so it must be installed first.
