package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/lifecycle"
)

func (s *session) printJSON(v any) error {
	enc := json.NewEncoder(s.stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// shorten replaces the home directory with ~.
func shorten(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + filepath.ToSlash(rest)
	}
	return path
}

func branchName(branch string) string { return cmp.Or(branch, "(detached)") }

type lsCmd struct {
	Path string `arg:"" optional:"" default:"." type:"path" help:"A path in the repo. Defaults to the current folder."`
	All  bool   `help:"List every worktree rig has set up, in any repo."`
	JSON bool   `name:"json" help:"Print JSON."`
}

func (c *lsCmd) Run(s *session) error {
	rig, err := s.rig(false)
	if err != nil {
		return err
	}
	views := []lifecycle.View{}
	if c.All {
		found, err := rig.ListAll(s.ctx)
		if err != nil {
			return err
		}
		views = append(views, found...)
	} else {
		checkout, err := git.Open(s.ctx, c.Path)
		if err != nil {
			return err
		}
		found, err := rig.List(s.ctx, checkout)
		if err != nil {
			return err
		}
		views = append(views, found...)
	}
	if c.JSON {
		return s.printJSON(views)
	}

	w := tabwriter.NewWriter(s.stdout, 0, 0, 3, ' ', 0)
	row := func(repo, branch, path, state string) {
		if c.All {
			fmt.Fprintf(w, "%s\t", repo)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", branch, path, state)
	}
	row("REPO", "BRANCH", "PATH", "STATE")
	for _, v := range views {
		row(v.Repo, branchName(v.Branch), shorten(v.Worktree), v.State)
	}
	return w.Flush()
}

type statusCmd struct {
	Path string `arg:"" optional:"" default:"." type:"path" help:"A path in the worktree. Defaults to the current folder."`
	JSON bool   `name:"json" help:"Print JSON."`
}

func (c *statusCmd) Run(s *session) error {
	rig, err := s.rig(false)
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
	v := rig.ViewUnrecorded(checkout)
	if ok {
		v = rig.View(rec, checkout)
	}
	if c.JSON {
		return s.printJSON(v)
	}

	w := tabwriter.NewWriter(s.stdout, 0, 0, 2, ' ', 0)
	line := func(label, value string) {
		if value != "" {
			fmt.Fprintf(w, "%s\t%s\n", label, value)
		}
	}
	line("state", v.State)
	line("error", v.Error)
	line("worktree", v.Worktree)
	line("branch", branchName(v.Branch))
	line("set up on", v.SetupBranch)
	line("changed", strings.Join(v.ChangedFingerprints, ", "))
	line("id", v.ID)
	line("config", v.ConfigDir)
	if !v.FinishedAt.IsZero() {
		line("finished", v.FinishedAt.Local().Format(time.DateTime))
	}
	if ok {
		if log := rig.Store.LogPath(rec.ID); fileExists(log) {
			line("log", log)
		}
	}
	return w.Flush()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

type envCmd struct {
	Path string `arg:"" optional:"" default:"." type:"path" help:"A path in the worktree. Defaults to the current folder."`
	JSON bool   `name:"json" help:"Print JSON."`
}

func (c *envCmd) Run(s *session) error {
	rig, err := s.rig(false)
	if err != nil {
		return err
	}
	rec, checkout, ok, err := rig.Find(s.ctx, c.Path)
	if err != nil {
		return err
	}
	dir := rec.ConfigDir
	if s.configDir != "" || !ok {
		if dir, err = s.configFor(checkout); err != nil {
			return err
		}
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	env := rig.Env(cfg, rec, ok, checkout)
	if c.JSON {
		return s.printJSON(env)
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if _, err := io.WriteString(s.stdout, name+"="+shellQuote(env[name])+"\n"); err != nil {
			return err
		}
	}
	return nil
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]*$`)

// shellQuote quotes value where a shell would otherwise change it.
func shellQuote(value string) string {
	if shellSafe.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
