package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/xdg"
)

type initCmd struct {
	Path string `arg:"" optional:"" default:"." type:"path" help:"A path in the repo. Defaults to the current folder."`
	Name string `placeholder:"DIR" help:"Name of the config folder. Defaults to the repo's name."`
}

const starter = `# Read by rig. See https://github.com/ewilazarus/rig for every setting.
version = %d
%s
# Values for hooks and templates: RIG_VAR_NODE_VERSION
# [vars]
# node-version = "22"

# Symlink assets/env.shared into every worktree as .env
# [[link]]
# source = "env.shared"
# target = ".env"

# Copy a file, or render it first if its name ends in .tmpl
# [[copy]]
# source    = "config.local.yaml.tmpl"
# target    = "config.local.yaml"
# overwrite = false

# Commands, or names of scripts in bin/
# [[hooks.on_setup]]
# commands = ["uv sync --frozen"]

# [[hooks.on_teardown]]
# commands = ["docker compose -p \"rig-$RIG_ID\" down -v"]
`

func (c *initCmd) Run(s *session) error {
	checkout, err := git.Open(s.ctx, c.Path)
	if err != nil {
		return err
	}
	origin, err := checkout.Origin(s.ctx)
	if err != nil {
		return err
	}

	dir := s.configDir
	if dir == "" {
		home, err := xdg.Config()
		if err != nil {
			return err
		}
		existing, err := config.Locate(home, origin, checkout.RepoDir)
		if err == nil {
			return fmt.Errorf("this repo already has a config: %s", existing)
		}
		if !errors.Is(err, config.ErrNoConfig) {
			return err
		}
		name := c.Name
		if name == "" {
			name = config.RepoName(origin, checkout.RepoDir)
		}
		if name != filepath.Base(name) || !filepath.IsLocal(name) || name == "." {
			return fmt.Errorf("%q can't be used as a folder name", name)
		}
		dir = filepath.Join(home, name)
	}

	file := filepath.Join(dir, config.FileName)
	if _, err := os.Stat(file); err == nil {
		return fmt.Errorf("%s already exists for another repo; pick another name with --name", dir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, sub := range []string{"assets", "bin"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	remote := ""
	if origin != "" {
		remote = fmt.Sprintf("remote = %q\n", config.NormalizeRemote(origin))
	}
	if err := os.WriteFile(file, fmt.Appendf(nil, starter, config.Version, remote), 0o644); err != nil {
		return err
	}
	s.ui.done("created %s", dir)
	return nil
}
