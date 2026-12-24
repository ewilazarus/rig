package lifecycle

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/ewilazarus/rig/internal/asset"
	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/hook"
	"github.com/ewilazarus/rig/internal/state"
)

// UpOptions are the inputs of Up.
type UpOptions struct {
	Checkout  git.Checkout
	ConfigDir string
	Vars      map[string]string
	As        string // branch to use for hook conditions
	Force     bool
	DryRun    bool
}

// dryRunID stands in for the ID of a worktree that has none yet.
const dryRunID = "00000000"

// Up makes a worktree ready. It does nothing if the worktree already is.
func (r *Rig) Up(ctx context.Context, opts UpOptions) (Outcome, error) {
	cfg, err := config.Load(opts.ConfigDir)
	if err != nil {
		return Outcome{}, err
	}
	if opts.DryRun {
		return r.previewUp(ctx, cfg, opts)
	}

	if err := r.settlePredecessor(opts.Checkout); err != nil {
		return Outcome{}, err
	}
	id, err := r.Store.Claim(opts.Checkout.GitDir)
	if err != nil {
		return Outcome{}, err
	}
	unlock, err := r.Store.Lock(id)
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()

	previous, _, err := r.Store.Load(id)
	if err != nil {
		return Outcome{}, err
	}
	if previous.Status == state.Ready && !opts.Force {
		return Outcome{Record: previous, Nothing: true}, nil
	}

	rec := newRecord(id, cfg, opts)
	env := hook.Env(inputs(rec, cfg, rec.Worktree, r.CacheDir(cfg.Dir), nil))
	actions, err := asset.Plan(ctx, cfg, opts.Checkout, env)
	if err != nil {
		if previous.Status == state.Ready {
			return Outcome{Record: previous}, err // nothing was touched
		}
		return Outcome{Record: rec}, r.finish(&rec, state.SetupFailed, err)
	}
	if err := r.Store.Save(rec); err != nil {
		return Outcome{}, err
	}

	commands := hook.Select(cfg.Hooks.OnSetup, cmp.Or(opts.As, rec.Branch))
	err = asset.Apply(ctx, r.Store, opts.Checkout, actions, r.Events.Asset)
	if err == nil {
		err = r.runHooks(ctx, rec, cfg, "setup", rec.Worktree, env, commands)
	}
	status := state.Ready
	if err != nil {
		status = state.SetupFailed
	}
	err = r.finish(&rec, status, err)
	return Outcome{Record: rec, Assets: actions, Hooks: commands}, err
}

func newRecord(id string, cfg *config.Config, opts UpOptions) state.Record {
	c := opts.Checkout
	return state.Record{
		ID: id, Worktree: c.Root, GitDir: c.GitDir, RepoDir: c.RepoDir, CommonDir: c.CommonDir,
		ConfigDir: cfg.Dir, Status: state.SettingUp, Branch: c.Branch, As: opts.As, Vars: opts.Vars,
		Fingerprints: hook.Fingerprints(c.Root, cfg.Fingerprints), StartedAt: time.Now().UTC(),
	}
}

func (r *Rig) previewUp(ctx context.Context, cfg *config.Config, opts UpOptions) (Outcome, error) {
	previous, ok, err := r.Store.Find(opts.Checkout.GitDir)
	if err != nil {
		return Outcome{}, err
	}
	if previous.Status == state.Ready && !opts.Force {
		return Outcome{Record: previous, Nothing: true}, nil
	}
	id := dryRunID
	if ok {
		id = previous.ID
	}
	rec := newRecord(id, cfg, opts)
	actions, err := asset.Plan(ctx, cfg, opts.Checkout, hook.Env(inputs(rec, cfg, rec.Worktree, r.CacheDir(cfg.Dir), nil)))
	return Outcome{Record: rec, Assets: actions, Hooks: hook.Select(cfg.Hooks.OnSetup, cmp.Or(opts.As, rec.Branch))}, err
}

// settlePredecessor deals with a deleted worktree that had the same path and
// was never torn down. One on the same branch is taken over, ID included, so
// that a later teardown finds whatever its setup created.
func (r *Rig) settlePredecessor(c git.Checkout) error {
	if _, ok, err := r.Store.Find(c.GitDir); ok || err != nil {
		return err
	}
	old, ok, err := r.goneAt(c.Root)
	if !ok || err != nil {
		return err
	}
	unlock, err := r.Store.Lock(old.ID)
	if err != nil {
		return err
	}
	defer unlock()

	if commands, err := Pending(old); err == nil && len(commands) == 0 {
		return r.Store.Delete(old.ID)
	}
	if old.Branch != c.Branch {
		return fmt.Errorf("a deleted worktree at this path (branch %s) was never torn down; run rig down first, or rig down --forget",
			cmp.Or(old.Branch, "detached"))
	}
	// Saved before the ID is adopted: the old status must not carry over.
	old.Status, old.GitDir, old.Error = state.SettingUp, c.GitDir, ""
	if err := r.Store.Save(old); err != nil {
		return err
	}
	return r.Store.Adopt(c.GitDir, old.ID)
}

// goneAt finds the record of a deleted worktree by its last known path.
func (r *Rig) goneAt(path string) (state.Record, bool, error) {
	// A damaged record of some other worktree must not block this one.
	records, _ := r.Store.List()
	for _, rec := range records {
		if rec.Worktree != path {
			continue
		}
		if _, live := rec.Root(); !live {
			return rec, true, nil
		}
	}
	return state.Record{}, false, nil
}
