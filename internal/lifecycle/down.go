package lifecycle

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/hook"
	"github.com/ewilazarus/rig/internal/state"
)

// DownOptions are the inputs of Down.
type DownOptions struct {
	Record    state.Record
	ConfigDir string // empty means the one setup used
	Vars      map[string]string
	As        string
	DryRun    bool
}

// Find returns the record that path refers to: a deleted worktree that was
// there, or else the live worktree containing it. checkout is empty for a
// deleted one. ok is false if a worktree is there but was never set up.
func (r *Rig) Find(ctx context.Context, path string) (rec state.Record, checkout git.Checkout, ok bool, err error) {
	gone, wasHere, err := r.goneAt(realPath(path))
	if err != nil {
		return state.Record{}, git.Checkout{}, false, err
	}
	checkout, err = git.Open(ctx, path)
	if wasHere && (err != nil || checkout.Root != gone.Worktree) {
		// A plain folder left at the old path may lie inside another checkout.
		return gone, git.Checkout{}, true, nil
	}
	if err != nil {
		return state.Record{}, git.Checkout{}, false, err
	}
	rec, ok, err = r.Store.Find(checkout.GitDir)
	if !ok && err == nil && wasHere {
		return gone, git.Checkout{}, true, nil
	}
	return rec, checkout, ok, err
}

// Down runs teardown hooks with the values setup used, then forgets the
// worktree. The worktree itself may be gone.
func (r *Rig) Down(ctx context.Context, opts DownOptions) (Outcome, error) {
	unlock, err := r.Store.Lock(opts.Record.ID)
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	rec, ok, err := r.Store.Load(opts.Record.ID)
	if err != nil {
		return Outcome{}, err
	}
	if !ok {
		return Outcome{Nothing: true}, nil
	}

	configDir := rec.ConfigDir
	if opts.ConfigDir != "" {
		configDir = opts.ConfigDir
	}
	cfg, err := config.Load(configDir)
	if err != nil {
		return Outcome{Record: rec}, err
	}
	commands := teardownHooks(cfg, rec, opts.As)
	if opts.DryRun {
		return Outcome{Record: rec, Hooks: commands}, nil
	}

	root, live := rec.Root()
	env := hook.Env(inputs(rec, cfg, root, r.CacheDir(cfg.Dir), opts.Vars))
	dir := root
	if !live {
		env[hook.GoneVar] = "1"
		dir = cfg.Dir
		if info, err := os.Stat(rec.RepoDir); err == nil && info.IsDir() {
			dir = rec.RepoDir
		}
	}

	rec.Status, rec.StartedAt, rec.FinishedAt = state.TearingDown, time.Now().UTC(), time.Time{}
	if err := r.Store.Save(rec); err != nil {
		return Outcome{}, err
	}
	if err := r.runHooks(ctx, rec, cfg, "teardown", dir, env, commands); err != nil {
		return Outcome{Record: rec}, r.finish(&rec, state.TeardownFailed, err)
	}
	return Outcome{Record: rec, Hooks: commands}, r.Store.Delete(rec.ID)
}

// Forget drops a record without running any hooks.
func (r *Rig) Forget(rec state.Record) error {
	unlock, err := r.Store.Lock(rec.ID)
	if err != nil {
		return err
	}
	defer unlock()
	return r.Store.Delete(rec.ID)
}

// Sweep drops the records of deleted worktrees that need no teardown.
func (r *Rig) Sweep() error {
	records, _ := r.Store.List() // damaged records are doctor's business
	var problems []error
	for _, rec := range records {
		if _, live := rec.Root(); live {
			continue
		}
		if commands, err := Pending(rec); err != nil || len(commands) > 0 {
			continue
		}
		if err := r.Forget(rec); err != nil && !errors.Is(err, state.ErrLocked) {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}
