package cli

import (
	"errors"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/lifecycle"
)

type downCmd struct {
	runFlags
	Forget bool `help:"Drop the record without running any hooks."`
}

func (c *downCmd) Run(s *session) error {
	vars, err := c.vars()
	if err != nil {
		return err
	}
	rig, err := s.rig(c.Verbose)
	if err != nil {
		return err
	}
	rec, checkout, ok, err := rig.Find(s.ctx, c.Path)
	if err != nil {
		return err
	}
	if err := rig.Sweep(); err != nil {
		return err
	}
	if !ok {
		_, err := s.configFor(checkout)
		if c.IfConfigured && errors.Is(err, config.ErrNoConfig) {
			return nil
		}
		if err != nil {
			return err
		}
		s.ui.done("nothing to tear down: this worktree isn't set up")
		return nil
	}
	if c.Forget {
		if err := rig.Forget(rec); err != nil {
			return err
		}
		s.ui.done("forgot %s; no hooks were run", rec.Worktree)
		return nil
	}

	configDir := s.configDir
	if configDir == "" && !config.Exists(rec.ConfigDir) && checkout.Root != "" {
		// The config may have been renamed since setup.
		if configDir, err = s.configFor(checkout); err != nil {
			return err
		}
	}
	out, err := rig.Down(s.ctx, lifecycle.DownOptions{
		Record: rec, ConfigDir: configDir, Vars: vars, As: c.As, DryRun: c.DryRun,
	})
	switch {
	case err != nil:
		return err
	case c.DryRun:
		s.preview("teardown", out)
	case checkout.Root == "":
		s.ui.done("torn down; %s was already gone", rec.Worktree)
	default:
		s.ui.done("torn down; the worktree is still here")
	}
	return nil
}
