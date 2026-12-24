// Package doctor looks for problems in a repo's config and in rig's records.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ewilazarus/rig/internal/asset"
	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/hook"
	"github.com/ewilazarus/rig/internal/lifecycle"
	"github.com/ewilazarus/rig/internal/platform"
)

// Level says how bad a finding is.
type Level string

const (
	Error   Level = "error"   // rig up or rig down will fail
	Warning Level = "warning" // suspicious, but may be intended
)

// Finding is one problem.
type Finding struct {
	Level   Level  `json:"level"`
	Message string `json:"message"`
	Fixable bool   `json:"fixable"`
	Fixed   bool   `json:"fixed"`

	fix func() error
}

// Fix repairs the problem. It must only be called on a fixable finding.
func (f *Finding) Fix() error {
	if err := f.fix(); err != nil {
		return err
	}
	f.Fixed = true
	return nil
}

// Options are the inputs of Check.
type Options struct {
	Rig       *lifecycle.Rig
	Checkout  git.Checkout
	ConfigDir string
}

// Check inspects the config and all records without changing anything.
func Check(ctx context.Context, opts Options) ([]Finding, error) {
	c := checker{}
	if err := c.config(opts); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.records(opts.Rig)
	return c.findings, nil
}

type checker struct{ findings []Finding }

func (c *checker) add(level Level, fix func() error, format string, args ...any) {
	c.findings = append(c.findings, Finding{
		Level: level, Message: fmt.Sprintf(format, args...), Fixable: fix != nil, fix: fix,
	})
}

// each reports every error joined in err separately.
func (c *checker) each(level Level, err error) {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, err := range joined.Unwrap() {
			c.each(level, err)
		}
	} else if err != nil {
		c.add(level, nil, "%v", err)
	}
}

func (c *checker) config(opts Options) error {
	cfg, err := config.Load(opts.ConfigDir)
	if err != nil {
		c.each(Error, err)
		return nil // the remaining checks need a config
	}

	rec, ok, err := opts.Rig.Store.Find(opts.Checkout.GitDir)
	if err != nil {
		return err
	}
	env := opts.Rig.Env(cfg, rec, ok, opts.Checkout)
	if !ok {
		env["RIG_ID"] = "00000000" // any value will do to try templates
	}
	for _, err := range asset.CheckSources(cfg, env) {
		c.each(Error, err)
	}

	scripts := c.hooks(cfg)
	c.unused(cfg.BinDir(), func(name string) bool { return scripts[name] })
	c.unused(cfg.AssetsDir(), func(name string) bool {
		for _, source := range sources(cfg) {
			if name == source || strings.HasPrefix(name, source+"/") {
				return true
			}
		}
		return false
	})
	return nil
}

func sources(cfg *config.Config) []string {
	var all []string
	for _, l := range cfg.Links {
		all = append(all, l.Source)
	}
	for _, cp := range cfg.Copies {
		all = append(all, cp.Source)
	}
	return all
}

// hooks checks hook groups and returns the scripts they name.
func (c *checker) hooks(cfg *config.Config) map[string]bool {
	scripts := make(map[string]bool)
	for _, event := range []struct {
		name   string
		groups []config.HookGroup
	}{{"on_setup", cfg.Hooks.OnSetup}, {"on_teardown", cfg.Hooks.OnTeardown}} {
		for i, group := range event.groups {
			if !slices.ContainsFunc(group.Commands, func(s string) bool { return strings.TrimSpace(s) != "" }) {
				c.add(Warning, nil, "hooks.%s group %d has no commands", event.name, i+1)
			}
			for _, command := range group.Commands {
				path, ok := hook.Script(cfg.BinDir(), command)
				if !ok || scripts[filepath.ToSlash(filepath.Clean(command))] {
					continue
				}
				scripts[filepath.ToSlash(filepath.Clean(command))] = true
				if info, err := os.Stat(path); err == nil && !platform.Executable(info) {
					// Whoever may read it may run it.
					mode := info.Mode().Perm() | info.Mode().Perm()&0o444>>2
					c.add(Warning, func() error { return os.Chmod(path, mode) }, "script %s is not executable", path)
				}
			}
		}
	}
	return scripts
}

func (c *checker) unused(dir string, used func(name string) bool) {
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch entry.Name() {
		case ".gitkeep", ".gitignore", ".DS_Store":
			return nil
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if used(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.IsDir() {
			c.add(Warning, nil, "%s is not used", path)
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.add(Warning, nil, "%v", err)
	}
}

func (c *checker) records(rig *lifecycle.Rig) {
	records, err := rig.Store.List()
	c.each(Warning, err)
	for _, rec := range records {
		if _, live := rec.Root(); live {
			continue
		}
		commands, err := lifecycle.Pending(rec)
		if err == nil && len(commands) == 0 {
			c.add(Warning, func() error { return rig.Forget(rec) }, "record of deleted worktree %s is no longer needed", rec.Worktree)
			continue
		}
		c.add(Warning, nil, "deleted worktree %s was never torn down; run rig down %s, or add --forget to skip its hooks",
			rec.Worktree, rec.Worktree)
	}
}
