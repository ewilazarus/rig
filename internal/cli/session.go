package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ewilazarus/rig/internal/asset"
	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/lifecycle"
	"github.com/ewilazarus/rig/internal/state"
	"github.com/ewilazarus/rig/internal/xdg"
)

// locate finds the worktree at path and the directory of its config.
func (s *session) locate(path string) (git.Checkout, string, error) {
	checkout, err := git.Open(s.ctx, path)
	if err != nil {
		return git.Checkout{}, "", err
	}
	dir, err := s.configFor(checkout)
	return checkout, dir, err
}

func (s *session) configFor(checkout git.Checkout) (string, error) {
	if s.configDir != "" {
		return s.configDir, nil
	}
	home, err := xdg.Config()
	if err != nil {
		return "", err
	}
	origin, err := checkout.Origin(s.ctx)
	if err != nil {
		return "", err
	}
	dir, err := config.Locate(home, origin, checkout.RepoDir)
	if errors.Is(err, config.ErrNoConfig) {
		return "", fmt.Errorf("%w; run rig init", err)
	}
	s.log.Debug("located config", "dir", dir, "worktree", checkout.Root)
	return dir, err
}

// rig returns the lifecycle with progress going to the terminal.
func (s *session) rig(verbose bool) (*lifecycle.Rig, error) {
	stateDir, err := xdg.State()
	if err != nil {
		return nil, err
	}
	cacheHome, err := xdg.Cache()
	if err != nil {
		return nil, err
	}
	r := &lifecycle.Rig{Store: state.New(stateDir), CacheHome: cacheHome}
	r.Events = lifecycle.Events{
		Asset: func(a asset.Action) { s.ui.step(string(a.Verb), a.Target, 0) },
		HookStart: func(event, command string) {
			if verbose {
				s.ui.step(event, oneLine(command), 0)
			} else {
				s.ui.working(event, oneLine(command))
			}
		},
		HookDone: func(event, command string, took time.Duration) {
			if !verbose {
				s.ui.step(event, oneLine(command), took)
			}
		},
	}
	if verbose {
		r.Events.Output = s.ui.w
	}
	return r, nil
}

// oneLine shortens a multi-line hook command for display.
func oneLine(command string) string {
	first, _, more := strings.Cut(strings.TrimSpace(command), "\n")
	if more {
		first += " ..."
	}
	return first
}
