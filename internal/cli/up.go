package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ewilazarus/rig/internal/asset"
	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/lifecycle"
)

// runFlags are shared by up and down.
type runFlags struct {
	Path    string   `arg:"" optional:"" default:"." type:"path" help:"A path in the worktree. Defaults to the current folder."`
	Var     []string `short:"v" sep:"none" placeholder:"KEY=VALUE" help:"Pass a variable to hooks and templates (repeatable)."`
	As      string   `placeholder:"BRANCH" help:"Evaluate hook conditions as if on this branch."`
	DryRun  bool     `short:"n" help:"Show what would happen."`
	Strict  bool     `help:"Fail in a repo without a config."`
	Verbose bool     `help:"Show hook output as it happens."`
}

// skip reports whether err only means that the repo has no config, which is
// fine unless --strict is set.
func (f *runFlags) skip(s *session, err error) bool {
	if f.Strict || !errors.Is(err, config.ErrNoConfig) {
		return false
	}
	s.ui.printf("nothing to do: %v\n", err)
	return true
}

func (f *runFlags) vars() (map[string]string, error) {
	vars := make(map[string]string, len(f.Var))
	for _, pair := range f.Var {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("--var %q must look like key=value", pair)
		}
		vars[name] = value
	}
	return vars, nil
}

type upCmd struct {
	runFlags
	Force bool `short:"f" help:"Run again even if ready."`
}

func (c *upCmd) Run(s *session) error {
	vars, err := c.vars()
	if err != nil {
		return err
	}
	checkout, dir, err := s.locate(c.Path)
	if c.skip(s, err) {
		return nil
	}
	if err != nil {
		return err
	}
	rig, err := s.rig(c.Verbose)
	if err != nil {
		return err
	}
	out, err := rig.Up(s.ctx, lifecycle.UpOptions{
		Checkout: checkout, ConfigDir: dir, Vars: vars, As: c.As, Force: c.Force, DryRun: c.DryRun,
	})
	switch {
	case err != nil:
		return err
	case out.Nothing:
		s.ui.done("already ready; use --force to run setup again")
	case c.DryRun:
		s.preview("setup", out)
	default:
		s.ui.done("ready")
	}
	return nil
}

// preview lists what a dry run found.
func (s *session) preview(event string, out lifecycle.Outcome) {
	for _, action := range out.Assets {
		s.ui.step(dryVerbs[action.Verb], action.Target, 0)
	}
	for _, command := range out.Hooks {
		s.ui.step(event, oneLine(command), 0)
	}
	s.ui.done("dry run: nothing was changed")
}

var dryVerbs = map[asset.Verb]string{asset.Linked: "link", asset.Copied: "copy", asset.Kept: "keep"}
