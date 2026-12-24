package main

import (
	"os"
	"path/filepath"
	"testing"
)

// repo creates an ordinary clone called "app" with one commit.
func (s *sandbox) repo() string {
	s.t.Helper()
	dir := filepath.Join(s.home, "code", "app")
	mustMkdir(s.t, dir)
	s.git(dir, "init", "-q", "-b", "main")
	mustWrite(s.t, filepath.Join(dir, "tracked.txt"), "original\n", 0o644)
	s.git(dir, "add", ".")
	s.git(dir, "commit", "-qm", "init")
	return dir
}

func (s *sandbox) worktree(repo, name, branch string) string {
	s.t.Helper()
	dir := filepath.Join(s.home, "code", name)
	s.git(repo, "worktree", "add", "-q", "-b", branch, dir)
	return dir
}

func (s *sandbox) configDir(name string) string {
	return filepath.Join(s.home, "config", "rig", name)
}

// config writes app's rig.toml. Other files are paths under the config
// directory; those in bin/ become executable.
func (s *sandbox) config(body string, files map[string]string) {
	s.t.Helper()
	dir := s.configDir("app")
	mustWrite(s.t, filepath.Join(dir, "rig.toml"), "version = 1\n"+body, 0o644)
	for name, content := range files {
		mode := os.FileMode(0o644)
		if filepath.Dir(name) == "bin" {
			mode = 0o755
		}
		mustWrite(s.t, filepath.Join(dir, name), content, mode)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestInitWithoutOrigin(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	r := s.must(0, repo, "init")
	contains(t, r.stderr, s.configDir("app"))
	for _, f := range []string{"rig.toml", "assets", "bin"} {
		if !exists(filepath.Join(s.configDir("app"), f)) {
			t.Errorf("%s was not created", f)
		}
	}
	contains(t, s.must(1, repo, "init").stderr, "already")
}

func TestInitRecordsOriginAndRefusesTakenName(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("remote = 'github.com/someone/app'", nil)
	s.git(repo, "remote", "add", "origin", "git@github.com:you/app.git")
	contains(t, s.must(1, repo, "init").stderr, "--name")
	s.must(0, repo, "init", "--name", "my-app")
	contains(t, read(t, filepath.Join(s.configDir("my-app"), "rig.toml")), `remote = "github.com/you/app"`)
	contains(t, s.must(1, repo, "init", "--name", "third").stderr, "already")
}

func TestInitRejectsNameThatIsAPath(t *testing.T) {
	s := newSandbox(t)
	s.must(1, s.repo(), "init", "--name", "../x")
	if exists(filepath.Join(s.home, "config", "x")) {
		t.Error("created a config outside the config folder")
	}
}

func TestInitOutsideAWorktree(t *testing.T) {
	s := newSandbox(t)
	contains(t, s.must(1, s.home, "init").stderr, "not a git worktree")
}

func TestEdit(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	contains(t, s.must(1, repo, "edit").stderr, "rig init")
	// A broken config must still open, or it couldn't be repaired.
	s.config("nonsense = ", nil)
	s.env = append(s.env, "VISUAL=", `EDITOR=printf '%s|'`)
	want := "--wait|" + filepath.Join(s.configDir("app"), "rig.toml") + "|"
	s.env = append(s.env, `EDITOR=printf '%s|' --wait`)
	if got := s.must(0, repo, "edit").stdout; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s.env = append(s.env, "EDITOR=false")
	s.must(1, repo, "edit")
}
