// Package git asks the installed git about a worktree. It never creates or
// deletes worktrees or branches.
package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotWorktree means a path is not inside a git worktree.
var ErrNotWorktree = errors.New("not a git worktree")

// Checkout describes one worktree. All paths are absolute and free of symlinks.
type Checkout struct {
	Root      string // top of the working tree
	GitDir    string // this worktree's own git directory
	CommonDir string // the git directory shared by all of the repo's worktrees
	RepoDir   string // the main checkout, or the bare repo
	Branch    string // empty on a detached HEAD
}

// Open finds the worktree containing path.
func Open(ctx context.Context, path string) (Checkout, error) {
	if info, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return Checkout{}, fmt.Errorf("%s: %w", path, ErrNotWorktree)
	}
	out, err := run(ctx, path, "rev-parse", "--path-format=absolute",
		"--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		if gitErr, ok := errors.AsType[*commandError](err); ok && gitErr.notWorktree() {
			return Checkout{}, fmt.Errorf("%s: %w", path, ErrNotWorktree)
		}
		return Checkout{}, err
	}

	lines := strings.Split(out, "\n")
	if len(lines) != 3 {
		return Checkout{}, fmt.Errorf("unexpected output from git rev-parse: %q", out)
	}
	for i, line := range lines {
		if lines[i], err = filepath.EvalSymlinks(line); err != nil {
			return Checkout{}, err
		}
	}
	c := Checkout{Root: lines[0], GitDir: lines[1], CommonDir: lines[2], RepoDir: lines[2]}
	if filepath.Base(c.CommonDir) == ".git" {
		c.RepoDir = filepath.Dir(c.CommonDir)
	}

	c.Branch, err = run(ctx, c.Root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !exitedWith(err, 1) { // 1 means a detached HEAD
		return Checkout{}, err
	}
	return c, nil
}

// Origin returns the URL of the origin remote, or "" if there is none.
func (c Checkout) Origin(ctx context.Context) (string, error) {
	out, err := run(ctx, c.Root, "config", "--get", "remote.origin.url")
	if exitedWith(err, 1) {
		return "", nil
	}
	return out, err
}

// Worktrees lists the repo's worktrees that exist on disk.
func (c Checkout) Worktrees(ctx context.Context) ([]Checkout, error) {
	out, err := run(ctx, c.Root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var found []Checkout
	for block := range strings.SplitSeq(out, "\n\n") {
		var path string
		var bare bool
		for lines := bufio.NewScanner(strings.NewReader(block)); lines.Scan(); {
			if p, ok := strings.CutPrefix(lines.Text(), "worktree "); ok {
				path = p
			}
			bare = bare || lines.Text() == "bare"
		}
		if bare || path == "" {
			continue
		}
		wt, err := Open(ctx, path)
		if errors.Is(err, ErrNotWorktree) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if wt.CommonDir == c.CommonDir {
			found = append(found, wt)
		}
	}
	return found, nil
}

// IsTracked reports whether rel is a tracked file, or a directory holding one.
func (c Checkout) IsTracked(ctx context.Context, rel string) (bool, error) {
	files, err := c.tracked(ctx, rel)
	return len(files) > 0, err
}

// SkipWorktree makes git ignore local changes to rel, or to every tracked file
// under it. Untracked paths are left alone.
func (c Checkout) SkipWorktree(ctx context.Context, rel string) error {
	files, err := c.tracked(ctx, rel)
	if err != nil || len(files) == 0 {
		return err
	}
	_, err = runInput(ctx, c.Root, strings.Join(files, "\x00")+"\x00",
		"update-index", "--skip-worktree", "-z", "--stdin")
	return err
}

func (c Checkout) tracked(ctx context.Context, rel string) ([]string, error) {
	out, err := run(ctx, c.Root, "--literal-pathspecs", "ls-files", "-z", "--", rel)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), nil
}

// Env returns the current environment without the variables git sets when it
// runs its own hooks. They would point git at a different worktree.
func Env() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_PREFIX", "GIT_OBJECT_DIRECTORY":
			return true
		}
		return false
	})
}

type commandError struct {
	args   []string
	stderr string
	err    error
}

func (e *commandError) Error() string {
	if e.stderr != "" {
		return fmt.Sprintf("git %s: %s", e.args[0], e.stderr)
	}
	return fmt.Sprintf("git %s: %v", e.args[0], e.err)
}

func (e *commandError) Unwrap() error { return e.err }

func (e *commandError) notWorktree() bool {
	return strings.Contains(e.stderr, "not a git repository") ||
		strings.Contains(e.stderr, "must be run in a work tree")
}

func exitedWith(err error, code int) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == code
}

func run(ctx context.Context, dir string, args ...string) (string, error) {
	return runInput(ctx, dir, "", args...)
}

func runInput(ctx context.Context, dir, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(Env(), "LC_ALL=C")
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", &commandError{args: args, stderr: strings.TrimSpace(stderr.String()), err: err}
	}
	return strings.TrimSuffix(stdout.String(), "\n"), nil
}

// IsSkipped reports whether rel is a tracked file marked by SkipWorktree.
func (c Checkout) IsSkipped(ctx context.Context, rel string) (bool, error) {
	out, err := run(ctx, c.Root, "--literal-pathspecs", "ls-files", "-v", "-z", "--", rel)
	return strings.HasPrefix(out, "S "), err
}
