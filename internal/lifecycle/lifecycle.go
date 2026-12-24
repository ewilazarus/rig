// Package lifecycle sets worktrees up and tears them down.
package lifecycle

import (
	"cmp"
	"context"
	"errors"
	"io"
	"path/filepath"
	"time"

	"github.com/ewilazarus/rig/internal/asset"
	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/hook"
	"github.com/ewilazarus/rig/internal/state"
)

// Rig holds what every operation shares.
type Rig struct {
	Store     *state.Store
	CacheHome string // holds one cache directory per repo
	Events    Events
}

// Events are called as work happens. Any of them may be nil.
type Events struct {
	Asset     func(asset.Action)
	HookStart func(event, command string)
	HookDone  func(event, command string, took time.Duration)
	Output    io.Writer // receives hook output as it is written
}

// Outcome says what an operation did, or would do in a dry run.
type Outcome struct {
	Record  state.Record
	Nothing bool // there was nothing to do
	Assets  []asset.Action
	Hooks   []string
}

// find returns the record of a live worktree. If the worktree or its repo has
// moved, the record is updated, so that it can still be found once deleted.
func (r *Rig) find(c git.Checkout) (state.Record, bool, error) {
	rec, ok, err := r.Store.Find(c.GitDir)
	if !ok || err != nil || rec.Worktree == c.Root && rec.GitDir == c.GitDir {
		return rec, ok, err
	}
	unlock, err := r.Store.Lock(rec.ID)
	if errors.Is(err, state.ErrLocked) {
		return rec, true, nil // whoever holds it is about to write the record
	}
	if err != nil {
		return rec, true, err
	}
	defer unlock()
	// Read again under the lock, or a result written meanwhile would be lost.
	if rec, ok, err = r.Store.Load(rec.ID); !ok || err != nil {
		return rec, ok, err
	}
	rec.Worktree, rec.GitDir, rec.RepoDir, rec.CommonDir = c.Root, c.GitDir, c.RepoDir, c.CommonDir
	return rec, true, r.Store.Save(rec)
}

// CacheDir is the cache shared by all worktrees that use a config.
func (r *Rig) CacheDir(configDir string) string {
	return filepath.Join(r.CacheHome, filepath.Base(configDir))
}

func (r *Rig) runHooks(ctx context.Context, rec state.Record, cfg *config.Config, event, dir string, env map[string]string, commands []string) error {
	runner := hook.Runner{
		Dir: dir, BinDir: cfg.BinDir(), Env: env, LogPath: r.Store.LogPath(rec.ID), Stream: r.Events.Output,
		OnStart: func(command string) {
			if r.Events.HookStart != nil {
				r.Events.HookStart(event, command)
			}
		},
		OnDone: func(command string, took time.Duration) {
			if r.Events.HookDone != nil {
				r.Events.HookDone(event, command, took)
			}
		},
	}
	return runner.Run(ctx, event, commands)
}

// finish records how an operation ended and returns its error.
func (r *Rig) finish(rec *state.Record, status state.Status, err error) error {
	rec.Status, rec.FinishedAt = status, time.Now().UTC()
	rec.Error = ""
	if errors.Is(err, context.Canceled) {
		rec.Error = "interrupted"
	} else if err != nil {
		rec.Error = err.Error()
	}
	return errors.Join(err, r.Store.Save(*rec))
}

// teardownHooks returns the teardown commands that apply to rec.
func teardownHooks(cfg *config.Config, rec state.Record, as string) []string {
	return hook.Select(cfg.Hooks.OnTeardown, cmp.Or(as, rec.As, rec.Branch))
}

// Pending returns the teardown commands a deleted worktree still needs. If its
// config can't be read there is no way to know, which is an error.
func Pending(rec state.Record) ([]string, error) {
	cfg, err := config.Load(rec.ConfigDir)
	if err != nil {
		return nil, err
	}
	return teardownHooks(cfg, rec, ""), nil
}

func inputs(rec state.Record, cfg *config.Config, worktree, cacheDir string, extra map[string]string) hook.Inputs {
	return hook.Inputs{
		ID: rec.ID, Branch: rec.Branch, Worktree: worktree, RepoDir: rec.RepoDir, CacheDir: cacheDir,
		Config: cfg, Vars: overlay(rec.Vars, extra), Fingerprints: rec.Fingerprints,
	}
}

// overlay merges variables by the names hooks see, so that a-b replaces a_b.
func overlay(base, extra map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(extra))
	for _, vars := range []map[string]string{base, extra} {
		for name, value := range vars {
			merged[config.EnvName(name)] = value
		}
	}
	return merged
}
