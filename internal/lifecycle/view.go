package lifecycle

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/hook"
	"github.com/ewilazarus/rig/internal/state"
)

// States shown in addition to the recorded ones.
const (
	NotSetUp = "not set up"
	Gone     = "gone, teardown never ran"
)

// View describes a worktree for display.
type View struct {
	Repo       string    `json:"repo"`
	Worktree   string    `json:"worktree"`
	Branch     string    `json:"branch"`
	State      string    `json:"state"`
	Error      string    `json:"error,omitempty"`
	ID         string    `json:"id,omitempty"`
	ConfigDir  string    `json:"config_dir,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	// SetupBranch is set if another branch has been checked out since setup.
	SetupBranch         string   `json:"setup_branch,omitempty"`
	ChangedFingerprints []string `json:"changed_fingerprints,omitempty"`
}

// List describes the repo's worktrees, followed by its deleted ones.
func (r *Rig) List(ctx context.Context, checkout git.Checkout) ([]View, error) {
	worktrees, err := checkout.Worktrees(ctx)
	if err != nil {
		return nil, err
	}
	var views []View
	for _, wt := range worktrees {
		rec, ok, err := r.find(wt)
		if err != nil {
			views = append(views, View{Repo: filepath.Base(wt.RepoDir), Worktree: wt.Root, Branch: wt.Branch, State: "unknown", Error: err.Error()})
			continue
		}
		views = append(views, r.view(rec, ok, wt))
	}
	// Only now: a moved repo's records looked deleted until find updated them.
	if err := r.Sweep(); err != nil {
		return nil, err
	}
	records, _ := r.Store.List()
	for _, rec := range records {
		if _, live := rec.Root(); !live && rec.CommonDir == checkout.CommonDir {
			views = append(views, r.View(rec, git.Checkout{}))
		}
	}
	return views, nil
}

// ListAll describes every recorded worktree of every repo.
func (r *Rig) ListAll(ctx context.Context) ([]View, error) {
	if err := r.Sweep(); err != nil {
		return nil, err
	}
	records, _ := r.Store.List()
	var views []View
	for _, rec := range records {
		var checkout git.Checkout
		if root, live := rec.Root(); live {
			checkout, _ = git.Open(ctx, root)
		}
		views = append(views, r.View(rec, checkout))
	}
	slices.SortFunc(views, func(a, b View) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Worktree, b.Worktree))
	})
	return views, nil
}

// View describes a recorded worktree. checkout is empty if it was deleted.
func (r *Rig) View(rec state.Record, checkout git.Checkout) View {
	return r.view(rec, true, checkout)
}

// ViewUnrecorded describes a worktree that was never set up.
func (r *Rig) ViewUnrecorded(checkout git.Checkout) View {
	return r.view(state.Record{}, false, checkout)
}

func (r *Rig) view(rec state.Record, ok bool, checkout git.Checkout) View {
	if !ok {
		return View{Repo: filepath.Base(checkout.RepoDir), Worktree: checkout.Root, Branch: checkout.Branch, State: NotSetUp}
	}
	v := View{
		Repo: filepath.Base(rec.RepoDir), Worktree: rec.Worktree, Branch: rec.Branch,
		State: string(rec.Status), Error: rec.Error, ID: rec.ID, ConfigDir: rec.ConfigDir, FinishedAt: rec.FinishedAt,
	}
	if rec.Status.InProgress() && !r.Store.Locked(rec.ID) {
		v.State, v.Error = string(state.SetupFailed), "interrupted"
		if rec.Status == state.TearingDown {
			v.State = string(state.TeardownFailed)
		}
	}
	if checkout.Root == "" {
		v.State = Gone
		return v
	}
	v.Worktree, v.Branch = checkout.Root, checkout.Branch
	if checkout.Branch != rec.Branch {
		v.SetupBranch = cmp.Or(rec.Branch, "(detached)")
	}
	if cfg, err := config.Load(rec.ConfigDir); err == nil {
		now := hook.Fingerprints(checkout.Root, cfg.Fingerprints)
		for _, fp := range cfg.Fingerprints {
			if now[fp.Name] != rec.Fingerprints[fp.Name] {
				v.ChangedFingerprints = append(v.ChangedFingerprints, fp.Name)
			}
		}
	}
	return v
}

// Env returns the variables that hooks see: those recorded by setup, or what
// setup would use now if it hasn't run.
func (r *Rig) Env(cfg *config.Config, rec state.Record, ok bool, checkout git.Checkout) map[string]string {
	if !ok {
		rec = newRecord("", cfg, UpOptions{Checkout: checkout})
	}
	worktree := cmp.Or(checkout.Root, rec.Worktree)
	env := hook.Env(inputs(rec, cfg, worktree, r.CacheDir(cfg.Dir), nil))
	if !ok {
		delete(env, "RIG_ID")
	}
	return env
}
