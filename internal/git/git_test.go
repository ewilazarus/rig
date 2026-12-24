package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func isolate(t *testing.T) string {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(k, v)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// newRepo creates "my app" with one commit on main.
func newRepo(t *testing.T) (base, repo string) {
	t.Helper()
	base = isolate(t)
	repo = filepath.Join(base, "my app")
	gitRun(t, base, "init", "-q", "-b", "main", repo)
	if err := os.MkdirAll(filepath.Join(repo, "conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"tracked.txt", "conf/a", "conf/b"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-qm", "init")
	return base, repo
}

func open(t *testing.T, path string) Checkout {
	t.Helper()
	c, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOpenOrdinaryCloneFromSubfolder(t *testing.T) {
	_, repo := newRepo(t)
	got := open(t, filepath.Join(repo, "conf"))
	want := Checkout{
		Root: repo, GitDir: filepath.Join(repo, ".git"), CommonDir: filepath.Join(repo, ".git"),
		RepoDir: repo, Branch: "main",
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestOpenLinkedWorktree(t *testing.T) {
	base, repo := newRepo(t)
	wt := filepath.Join(base, "auth tree")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "feat/auth", wt)
	got := open(t, wt)
	if got.Root != wt || got.Branch != "feat/auth" || got.RepoDir != repo ||
		got.CommonDir != filepath.Join(repo, ".git") ||
		filepath.Dir(got.GitDir) != filepath.Join(repo, ".git", "worktrees") {
		t.Errorf("got %+v", got)
	}
}

func TestOpenWorktreeOfBareClone(t *testing.T) {
	base, repo := newRepo(t)
	for _, tc := range []struct{ name, gitDir, repoDir string }{
		{"named", filepath.Join(base, "app.git"), filepath.Join(base, "app.git")},
		{"dot git", filepath.Join(base, "root", ".git"), filepath.Join(base, "root")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gitRun(t, base, "clone", "-q", "--bare", repo, tc.gitDir)
			wt := filepath.Join(base, "wt-"+tc.name)
			gitRun(t, tc.gitDir, "worktree", "add", "-q", wt, "main")
			if got := open(t, wt); got.RepoDir != tc.repoDir || got.CommonDir != tc.gitDir {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestOpenDetachedHead(t *testing.T) {
	_, repo := newRepo(t)
	gitRun(t, repo, "checkout", "-q", "--detach")
	if got := open(t, repo); got.Branch != "" {
		t.Errorf("Branch = %q, want empty", got.Branch)
	}
}

func TestOpenUnbornBranch(t *testing.T) {
	base := isolate(t)
	gitRun(t, base, "init", "-q", "-b", "trunk", ".")
	if got := open(t, base); got.Branch != "trunk" {
		t.Errorf("Branch = %q", got.Branch)
	}
}

func TestOpenOutsideAWorktree(t *testing.T) {
	base, repo := newRepo(t)
	bare := filepath.Join(base, "bare.git")
	gitRun(t, base, "clone", "-q", "--bare", repo, bare)
	for _, dir := range []string{base, bare, filepath.Join(base, "missing")} {
		if _, err := Open(context.Background(), dir); !errors.Is(err, ErrNotWorktree) {
			t.Errorf("Open(%s) = %v, want ErrNotWorktree", dir, err)
		}
	}
}

func TestOpenThroughSymlinkIsTheSameWorktree(t *testing.T) {
	base, repo := newRepo(t)
	link := filepath.Join(base, "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	if a, b := open(t, repo), open(t, link); a != b {
		t.Errorf("%+v != %+v", a, b)
	}
}

func TestOpenIgnoresInheritedGitEnvironment(t *testing.T) {
	base, repo := newRepo(t)
	other := filepath.Join(base, "other")
	gitRun(t, base, "init", "-q", "-b", "elsewhere", other)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	if got := open(t, repo); got.Root != repo || got.Branch != "main" {
		t.Errorf("got %+v", got)
	}
}

func TestOrigin(t *testing.T) {
	_, repo := newRepo(t)
	c := open(t, repo)
	if got, err := c.Origin(context.Background()); err != nil || got != "" {
		t.Errorf("no origin: got %q, %v", got, err)
	}
	gitRun(t, repo, "remote", "add", "origin", "git@github.com:you/app.git")
	if got, err := c.Origin(context.Background()); err != nil || got != "git@github.com:you/app.git" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestWorktrees(t *testing.T) {
	base, repo := newRepo(t)
	kept, deleted, bare := filepath.Join(base, "kept"), filepath.Join(base, "deleted"), filepath.Join(base, "b.git")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "feat/kept", kept)
	gitRun(t, repo, "worktree", "add", "-q", "--detach", deleted)
	if err := os.RemoveAll(deleted); err != nil {
		t.Fatal(err)
	}
	got, err := open(t, kept).Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != open(t, repo) || got[1] != open(t, kept) {
		t.Errorf("got %+v", got)
	}

	gitRun(t, base, "clone", "-q", "--bare", repo, bare)
	wt := filepath.Join(base, "from-bare")
	gitRun(t, bare, "worktree", "add", "-q", wt, "main")
	got, err = open(t, wt).Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Root != wt {
		t.Errorf("bare repo itself must not be listed: %+v", got)
	}
}

func TestIsTracked(t *testing.T) {
	_, repo := newRepo(t)
	c := open(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "new[1].txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"tracked.txt": true, "conf": true, "conf/a": true,
		"new[1].txt": false, "missing": false, "*.txt": false,
	} {
		if got, err := c.IsTracked(context.Background(), path); err != nil || got != want {
			t.Errorf("IsTracked(%q) = %v, %v; want %v", path, got, err, want)
		}
	}
}

func TestSkipWorktree(t *testing.T) {
	_, repo := newRepo(t)
	c := open(t, repo)
	for _, path := range []string{"tracked.txt", "conf", "untracked"} {
		if err := c.SkipWorktree(context.Background(), path); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(repo, "conf")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := gitRun(t, repo, "status", "--porcelain"); got != "" {
		t.Errorf("status = %q, want clean", got)
	}
}
