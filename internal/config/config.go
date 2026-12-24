// Package config finds, reads and checks a repo's rig.toml.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// FileName is the config file inside a repo's config directory.
const FileName = "rig.toml"

// Version is the only config version this rig understands.
const Version = 1

// Prefixes of the variables built from user-chosen names.
const (
	VarPrefix         = "RIG_VAR_"
	FingerprintPrefix = "RIG_FINGERPRINT_"
)

// Config is a checked rig.toml.
type Config struct {
	Dir          string
	Version      int
	Remote       string
	Vars         map[string]string
	Links        []Link
	Copies       []Copy
	Fingerprints []Fingerprint
	Hooks        Hooks
}

// Link puts a symlink to an asset in the worktree.
type Link struct {
	Source   string `toml:"source"`
	Target   string `toml:"target"`
	Override bool   `toml:"override"`
}

// Copy puts a copy, or a rendered template, of an asset in the worktree.
type Copy struct {
	Source    string
	Target    string
	Override  bool
	Overwrite bool
}

// Fingerprint names a hash over files in the worktree.
type Fingerprint struct {
	Name  string   `toml:"name"`
	Files []string `toml:"files"`
}

// Hooks holds the commands for each event.
type Hooks struct {
	OnSetup    []HookGroup `toml:"on_setup"`
	OnTeardown []HookGroup `toml:"on_teardown"`
}

// HookGroup is a list of commands that run if its conditions hold.
type HookGroup struct {
	Commands   []string   `toml:"commands"`
	Conditions Conditions `toml:"conditions"`
}

// Conditions are branch globs. An empty one is not checked.
type Conditions struct {
	IfBranchMatches    string `toml:"if_branch_matches"`
	IfBranchNotMatches string `toml:"if_branch_not_matches"`
}

// AssetsDir holds the sources of links and copies.
func (c *Config) AssetsDir() string { return filepath.Join(c.Dir, "assets") }

// BinDir holds hook scripts.
func (c *Config) BinDir() string { return filepath.Join(c.Dir, "bin") }

type file struct {
	Version      int            `toml:"version"`
	Remote       string         `toml:"remote"`
	Vars         map[string]any `toml:"vars"`
	Links        []Link         `toml:"link"`
	Copies       []fileCopy     `toml:"copy"`
	Fingerprints []Fingerprint  `toml:"fingerprint"`
	Hooks        Hooks          `toml:"hooks"`
}

type fileCopy struct {
	Source    string `toml:"source"`
	Target    string `toml:"target"`
	Override  bool   `toml:"override"`
	Overwrite *bool  `toml:"overwrite"`
}

// Load reads and checks the config in dir. The error lists every problem found.
func Load(dir string) (*Config, error) {
	path := filepath.Join(dir, FileName)
	var f file
	meta, err := toml.DecodeFile(path, &f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	c := &Config{
		Dir: dir, Version: f.Version, Remote: f.Remote,
		Links: f.Links, Fingerprints: f.Fingerprints, Hooks: f.Hooks,
	}
	var problems []error
	report := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf("%s: "+format, append([]any{path}, args...)...))
	}

	switch {
	case !meta.IsDefined("version"):
		report("version is missing; add version = %d", Version)
	case f.Version != Version:
		report("version %d is not supported; this rig reads version %d", f.Version, Version)
	}
	for _, key := range meta.Undecoded() {
		report("unknown setting %s", key)
	}

	for name, value := range f.Vars {
		switch value.(type) {
		case string, int64, float64, bool:
			if c.Vars == nil {
				c.Vars = make(map[string]string)
			}
			c.Vars[name] = fmt.Sprint(value)
		default:
			report("vars.%s must be a string, number or boolean", name)
		}
	}
	for _, fc := range f.Copies {
		c.Copies = append(c.Copies, Copy{
			Source: fc.Source, Target: fc.Target, Override: fc.Override,
			Overwrite: fc.Overwrite == nil || *fc.Overwrite,
		})
	}

	c.checkAssets(report)
	c.checkNames(report)
	if len(problems) > 0 {
		slices.SortFunc(problems, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
		return nil, errors.Join(problems...)
	}
	return c, nil
}

type reporter func(format string, args ...any)

// checkAssets cleans every source and target, and reports unusable ones.
func (c *Config) checkAssets(report reporter) {
	var targets []string
	check := func(kind string, source, target *string) {
		for _, p := range []struct {
			label string
			path  *string
		}{{"source", source}, {"target", target}} {
			if *p.path == "" {
				report("%s %s is missing", kind, p.label)
				return
			}
			if !filepath.IsLocal(*p.path) || filepath.Clean(*p.path) == "." {
				report("%s %s %q must be a path inside its folder", kind, p.label, *p.path)
				return
			}
			*p.path = filepath.ToSlash(filepath.Clean(*p.path))
		}
		if first, _, _ := strings.Cut(*target, "/"); strings.EqualFold(first, ".git") {
			report("%s target %q is inside .git", kind, *target)
		}
		for _, other := range targets {
			if other == *target || within(other, *target) || within(*target, other) {
				report("targets %q and %q clash", other, *target)
			}
		}
		targets = append(targets, *target)
	}
	for i := range c.Links {
		check("link", &c.Links[i].Source, &c.Links[i].Target)
	}
	for i := range c.Copies {
		check("copy", &c.Copies[i].Source, &c.Copies[i].Target)
	}
}

func within(parent, child string) bool { return strings.HasPrefix(child, parent+"/") }

func (c *Config) checkNames(report reporter) {
	vars := make(map[string]bool)
	for name := range c.Vars {
		key := VarPrefix + EnvName(name)
		if vars[key] {
			report("two vars both become %s", key)
		}
		vars[key] = true
	}
	prints := make(map[string]bool)
	for _, fp := range c.Fingerprints {
		if strings.TrimSpace(fp.Name) == "" {
			report("fingerprint name is missing")
			continue
		}
		key := FingerprintPrefix + EnvName(fp.Name)
		if prints[key] {
			report("two fingerprints both become %s", key)
		}
		prints[key] = true
		for _, f := range fp.Files {
			if !filepath.IsLocal(f) {
				report("fingerprint %s: file %q must be a path inside the worktree", fp.Name, f)
			}
		}
	}
}

var notEnvChar = regexp.MustCompile(`[^A-Z0-9]`)

// EnvName turns a name into the form used in environment variables.
func EnvName(name string) string {
	return notEnvChar.ReplaceAllString(strings.ToUpper(name), "_")
}

// Exists reports whether dir holds a config file, readable or not.
func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, FileName))
	return err == nil
}
