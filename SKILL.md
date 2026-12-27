---
name: rig
description: Use when working in a repo whose git worktrees are set up with the `rig` CLI, when creating or removing a git worktree, when a fresh worktree is missing its .env, dependencies or database, when writing or fixing a rig.toml, or when `rig up` or `rig down` fails.
---

# rig

`rig up` makes an existing git worktree ready to work in: it links and copies files, then runs
setup hooks. `rig down` runs teardown hooks for what lives outside the worktree, such as
containers and databases. `rig` never creates or deletes worktrees; use `git worktree` for that.

This is about `rig`, the worktree tool. R's installation manager has the same name: if
`rig --help` doesn't mention worktrees, you have the wrong one.

## Working in a worktree

```sh
git worktree add ../auth -b feat/auth
rig up ../auth                       # does nothing if the repo has no config

# ... work ...

rig down ../auth                     # before removing: hooks may need its files
git worktree remove ../auth
```

- If `rig down` fails, fix the cause and run it again before removing the worktree.
- `rig up` does nothing if the worktree is ready, so it is safe to repeat. After a failure, plain
  `rig up` tries again.
- `rig up --force` runs setup again on a ready worktree. It **replaces copied files**, including
  local edits, unless their entry has `overwrite = false`.
- `rig down` leaves the worktree, its links and its copies in place.

## Commands

Commands take an optional path and default to the current folder.

| Goal | Command |
|---|---|
| Preview without changing anything | `rig up -n`, `rig down -n` |
| Check one worktree | `rig status --json` |
| List this repo's worktrees, or every repo's | `rig ls --json`, `rig ls --all --json` |
| See the variables hooks get | `rig env --json` |
| Check the config; repair safe problems | `rig doctor --json`; `rig doctor --fix` |
| Pass a variable to hooks and templates | `rig up -v key=value` |
| Show hook output live | `rig up --verbose` |
| Create a config for this repo | `rig init` |

`-v` means `--var`, not verbose. `rig edit` opens an editor, so edit `rig.toml` directly instead.

JSON goes to stdout; progress and errors go to stderr.

| Exit code | Meaning |
|---|---|
| `0` | Success |
| `1` | Failure |
| `2` | Wrong usage |
| `75` | Another `rig` is working on this worktree. Wait, then try again |

`state` in the JSON is one of `not set up`, `setting up`, `ready`, `setup failed`, `tearing down`,
`teardown failed`, `gone, teardown never ran` or `unknown`.

## When something fails

1. Run `rig status`. It shows the last error and the path of the full hook log.
2. Run `rig doctor` to check the config.
3. Fix the cause, then run `rig up` or `rig down` again.

| Symptom | What to do |
|---|---|
| `no config for this repo` | `rig` isn't set up for this repo. `rig up` and `rig down` still exit `0` unless you add `--strict`. Run `rig init` only if the user wants it |
| `git tracks this file` | Pick another target. Set `override = true` only if replacing it in the worktree is intended |
| `target already exists` | A file is where a link should go. Look at it before moving or deleting it |
| `changed_fingerprints` in the status | Those files changed since setup. Run `rig up --force` if setup needs to run again |
| `gone, teardown never ran` | The worktree was deleted first. Run `rig down <old path>` |
| A hook waits for input or a password | Hooks can't ask questions. Make the command non-interactive |

`rig down --forget` drops the record **without** running teardown, so containers and databases may
be left behind. Use it only when teardown can never succeed and the user agrees.

## Writing a config

The config is personal and lives outside the repo. Don't add it to the repo. `rig init` prints
the folder it creates, and `config_dir` in `rig status --json` gives it once a worktree is set up:

```
~/.config/rig/<repo>/       follows $XDG_CONFIG_HOME
├── rig.toml
├── assets/                 what links and copies point to
└── bin/                    hook scripts, which must be executable
```

```toml
version = 1                      # required
remote  = "github.com/you/app"   # matches the repo's origin; rig init fills it in

[vars]
node-version = "22"              # RIG_VAR_NODE_VERSION

[[link]]                         # a symlink: editing it edits the shared original
source = "env.shared"            # inside assets/
target = ".env"                  # inside the worktree

[[copy]]                         # the worktree's own file or folder
source    = "config.local.yaml.tmpl"   # .tmpl: rendered first, e.g. {{ .RIG_BRANCH }}
target    = "config.local.yaml"
overwrite = false                # keep local edits when setup runs again

[[fingerprint]]                  # RIG_FINGERPRINT_DEPS, a hash of these files
name  = "deps"
files = ["uv.lock", "pyproject.toml"]

[[hooks.on_setup]]
commands = ["uv sync --frozen", "start_db"]   # start_db is a script in bin/

[[hooks.on_teardown]]
conditions = { if_branch_not_matches = "main" }   # or if_branch_matches; * also matches /
commands   = ["docker compose -p \"rig-$RIG_ID\" down -v"]
```

- Unknown settings are errors. Don't guess at keys.
- **Setup hooks must be safe to run more than once.** They run again after a failure and with `--force`.
- Name containers, databases and the like after `$RIG_ID`, which is unique to each worktree, and
  remove them in a teardown hook.
- Teardown hooks may run after the worktree was deleted. `RIG_GONE` is then `1`, and they start in
  the main checkout.
- Commands run in order and stop at the first failure. Each runs in its own process, so `cd` and
  `export` don't carry over to the next.
- `rig cache get|set|exists` works only in `bin/` scripts, and all of a repo's worktrees share the
  cache. Use it for shared results such as a Docker image, never to skip something installed inside
  a worktree, such as `.venv`.

After editing, run `rig doctor`, then `rig up -n`, then `rig up`. If the worktree was already
ready, add `--force` to the last two.

The [README](https://github.com/ewilazarus/rig#readme) covers everything else.
