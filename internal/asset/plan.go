// Package asset puts links, copies and rendered templates into a worktree.
package asset

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	slash "path"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
)

// TemplateSuffix marks sources that are rendered rather than copied.
const TemplateSuffix = ".tmpl"

// Verb says what an action does.
type Verb string

const (
	Linked Verb = "linked"
	Copied Verb = "copied"
	Kept   Verb = "kept" // already in place
)

// Action is one [[link]] or [[copy]] entry, checked and ready to apply.
type Action struct {
	Verb   Verb
	Target string // relative to the worktree

	link    string // where a link points
	files   []file // what a copy writes
	mark    bool   // tell git to ignore changes to the tracked target
	exclude []string
}

type file struct {
	source  string
	target  string // relative to the worktree, with forward slashes
	mode    fs.FileMode
	content []byte // set for rendered templates only
	render  bool
}

// Plan checks every entry against the worktree without changing anything. The
// error lists every problem found.
func Plan(ctx context.Context, cfg *config.Config, checkout git.Checkout, env map[string]string) ([]Action, error) {
	root, err := os.OpenRoot(checkout.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	p := planner{ctx: ctx, cfg: cfg, checkout: checkout, root: root, env: env}

	var actions []Action
	var problems []error
	add := func(kind, target string, action Action, err error) {
		if err != nil {
			problems = append(problems, fmt.Errorf("%s %s: %w", kind, target, err))
			return
		}
		action.Target = target
		actions = append(actions, action)
	}
	for _, c := range cfg.Copies {
		action, err := p.copy(c)
		add("copy", c.Target, action, err)
	}
	for _, l := range cfg.Links {
		action, err := p.link(l)
		add("link", l.Target, action, err)
	}
	return actions, errors.Join(problems...)
}

// CheckSources reports missing sources and broken templates.
func CheckSources(cfg *config.Config, env map[string]string) []error {
	var problems []error
	for _, l := range cfg.Links {
		if _, err := statSource(cfg, l.Source); err != nil {
			problems = append(problems, fmt.Errorf("link %s: %w", l.Target, err))
		}
	}
	for _, c := range cfg.Copies {
		if _, _, err := sourceFiles(cfg, c, env); err != nil {
			problems = append(problems, fmt.Errorf("copy %s: %w", c.Target, err))
		}
	}
	return problems
}

type planner struct {
	ctx      context.Context // lives as long as one Plan call
	cfg      *config.Config
	checkout git.Checkout
	root     *os.Root
	env      map[string]string
}

var (
	errTracked = errors.New("git tracks this file; set override = true to replace it here")
	errSymlink = errors.New("a symlink is in the way")
)

func (p *planner) link(l config.Link) (Action, error) {
	source := filepath.Join(p.cfg.AssetsDir(), l.Source)
	if _, err := statSource(p.cfg, l.Source); err != nil {
		return Action{}, err
	}
	action := Action{Verb: Linked, link: source, mark: l.Override}
	// Ignoring an overridden target is harmless for a tracked file, and needed
	// where a link takes the place of a tracked folder.
	action.exclude = []string{l.Target}

	info, err := p.lstat(l.Target)
	if err != nil || info == nil {
		return action, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		if to, err := os.Readlink(filepath.Join(p.checkout.Root, l.Target)); err == nil && to == source {
			action.Verb = Kept
			return action, nil
		}
	}
	tracked, err := p.checkout.IsTracked(p.ctx, l.Target)
	switch {
	case err != nil:
		return Action{}, err
	case tracked && !l.Override:
		return Action{}, errTracked
	case !l.Override:
		return Action{}, errors.New("target already exists")
	case info.IsDir() && !tracked:
		return Action{}, errors.New("target is a folder git doesn't track; delete it first")
	}
	return action, nil
}

func (p *planner) copy(c config.Copy) (Action, error) {
	files, isDir, err := sourceFiles(p.cfg, c, p.env)
	if err != nil {
		return Action{}, err
	}
	if info, err := p.lstat(c.Target); err != nil {
		return Action{}, err
	} else if isDir && info != nil && !info.IsDir() {
		return Action{}, errors.New("source is a folder but the target is not")
	}

	action := Action{Verb: Copied, mark: c.Override}
	for _, f := range files {
		keep, err := p.checkFile(c, f)
		if err != nil {
			if f.target != c.Target {
				err = fmt.Errorf("%s: %w", f.target, err)
			}
			return Action{}, err
		}
		if !keep {
			action.files = append(action.files, f)
		}
		if !c.Override {
			action.exclude = append(action.exclude, f.target)
		}
	}
	if len(action.files) == 0 {
		action.Verb = Kept
	}
	return action, nil
}

// checkFile reports whether the file already at f.target should be left alone.
func (p *planner) checkFile(c config.Copy, f file) (keep bool, err error) {
	info, err := p.lstat(f.target)
	if err != nil || info == nil {
		return false, err
	}
	if info.IsDir() {
		return false, errors.New("target is a folder but the source is not")
	}
	if c.Override {
		if c.Overwrite {
			return false, nil
		}
		// The original is always there on the first run. The mark shows
		// whether rig has replaced it yet.
		tracked, err := p.checkout.IsTracked(p.ctx, f.target)
		if err != nil || !tracked {
			return !tracked, err
		}
		return p.checkout.IsSkipped(p.ctx, f.target)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return false, errSymlink
	}
	tracked, err := p.checkout.IsTracked(p.ctx, f.target)
	if err != nil {
		return false, err
	}
	if tracked {
		return false, errTracked
	}
	return !c.Overwrite, nil
}

// lstat returns nil if target doesn't exist. Going through os.Root makes it
// fail if a symlink on the way leads out of the worktree.
func (p *planner) lstat(target string) (fs.FileInfo, error) {
	info, err := p.root.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

func statSource(cfg *config.Config, source string) (fs.FileInfo, error) {
	path := filepath.Join(cfg.AssetsDir(), source)
	info, err := os.Stat(path) // follows links: dotfile managers use them
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("source is missing: %s", path)
	}
	return info, err
}

// sourceFiles lists the files that c copies, with templates rendered.
func sourceFiles(cfg *config.Config, c config.Copy, env map[string]string) (files []file, isDir bool, err error) {
	info, err := statSource(cfg, c.Source)
	if err != nil {
		return nil, false, err
	}
	path := filepath.Join(cfg.AssetsDir(), c.Source)
	if !info.IsDir() {
		f, err := newFile(path, c.Target, info, env)
		return []file{f}, false, err
	}

	seen := make(map[string]bool)
	var walk func(dir, target string) error
	walk = func(dir, target string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if info.IsDir() {
				if err := walk(path, slash.Join(target, entry.Name())); err != nil {
					return err
				}
				continue
			}
			f, err := newFile(path, slash.Join(target, strings.TrimSuffix(entry.Name(), TemplateSuffix)), info, env)
			if err != nil {
				return err
			}
			if seen[f.target] {
				return fmt.Errorf("two sources become %s", f.target)
			}
			seen[f.target] = true
			files = append(files, f)
		}
		return nil
	}
	err = walk(path, c.Target)
	return files, true, err
}

func newFile(source, target string, info fs.FileInfo, env map[string]string) (file, error) {
	f := file{source: source, target: target, mode: info.Mode().Perm()}
	if !info.Mode().IsRegular() {
		return file{}, fmt.Errorf("%s is not a regular file", source)
	}
	if !strings.HasSuffix(source, TemplateSuffix) {
		return f, nil
	}
	text, err := os.ReadFile(source)
	if err != nil {
		return file{}, err
	}
	tmpl, err := template.New(filepath.Base(source)).Option("missingkey=error").Parse(string(text))
	if err != nil {
		return file{}, err
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, env); err != nil {
		return file{}, err
	}
	f.content, f.render = out.Bytes(), true
	return f, nil
}
