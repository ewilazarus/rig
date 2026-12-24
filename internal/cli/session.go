package cli

import (
	"errors"
	"fmt"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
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
