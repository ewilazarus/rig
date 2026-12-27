package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const downConfig = `
[[fingerprint]]
name = "deps"
files = ["tracked.txt"]
[[link]]
source = "env"
target = ".env"
[[hooks.on_setup]]
commands = ["echo $RIG_BRANCH $RIG_VAR_X $RIG_FINGERPRINT_DEPS > $RIG_REPO_DIR/../setup"]
[[hooks.on_teardown]]
commands = ["echo $RIG_BRANCH $RIG_VAR_X $RIG_FINGERPRINT_DEPS > $RIG_REPO_DIR/../teardown", "echo \"$RIG_GONE|$PWD|$RIG_WORKTREE|$RIG_EVENT\" > $RIG_REPO_DIR/../where"]
`

func (s *sandbox) downSetup() (repo, wt string) {
	s.t.Helper()
	repo = s.repo()
	s.config(downConfig, map[string]string{"assets/env": ""})
	wt = s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up", "-v", "x=1")
	return repo, wt
}

func (s *sandbox) code(name string) string { return filepath.Join(s.home, "code", name) }

func (s *sandbox) records() int {
	found, _ := filepath.Glob(filepath.Join(s.home, "state", "rig", "worktrees", "*.json"))
	return len(found)
}

func TestDownSeesWhatSetupSaw(t *testing.T) {
	s := newSandbox(t)
	_, wt := s.downSetup()
	s.git(wt, "switch", "-qc", "feat/later")
	mustWrite(t, filepath.Join(wt, "tracked.txt"), "changed", 0o644)

	r := s.must(0, wt, "down")
	contains(t, r.stderr, "teardown", "still here")
	setup, teardown := read(t, s.code("setup")), read(t, s.code("teardown"))
	if setup != teardown || !strings.HasPrefix(setup, "feat/auth 1 ") {
		t.Errorf("setup saw %q, teardown saw %q", setup, teardown)
	}
	if got, want := read(t, s.code("where")), "|"+shellPath(wt)+"|"+wt+"|teardown\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if !exists(filepath.Join(wt, ".env")) {
		t.Error("down removed a link")
	}
	if s.records() != 0 {
		t.Error("the record was kept")
	}

	os.Remove(s.code("teardown"))
	contains(t, s.must(0, wt, "down").stderr, "nothing to")
	if exists(s.code("teardown")) {
		t.Error("teardown ran twice")
	}
	contains(t, s.must(0, wt, "up").stderr, "ready") // and can be set up again
}

func TestDownFlagsWin(t *testing.T) {
	s := newSandbox(t)
	_, wt := s.downSetup()
	s.must(0, wt, "down", "-v", "x=2")
	contains(t, read(t, s.code("teardown")), "feat/auth 2 ")
}

func TestDownRemembersAs(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardown]]\nconditions = { if_branch_matches = 'me/*' }\ncommands = ['touch ran']", nil)
	s.must(0, repo, "up", "--as", "me/x")
	s.must(0, repo, "down")
	if !exists(filepath.Join(repo, "ran")) {
		t.Error("--as from setup was forgotten")
	}
}

func TestDownFollowsMove(t *testing.T) {
	s := newSandbox(t)
	repo, wt := s.downSetup()
	moved := s.code("moved")
	s.git(repo, "worktree", "move", wt, moved)
	s.must(0, moved, "down")
	contains(t, read(t, s.code("where")), "|"+shellPath(moved)+"|"+moved+"|")
}

func TestDownAfterFailedSetup(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['false']\n[[hooks.on_teardown]]\ncommands = ['touch cleaned']", nil)
	s.must(1, repo, "up")
	s.must(0, repo, "down")
	if !exists(filepath.Join(repo, "cleaned")) {
		t.Error("teardown did not run")
	}
}

func TestDownFailureKeepsRecord(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardown]]\ncommands = ['echo stuck; test -e ok']", nil)
	s.must(0, repo, "up")
	contains(t, s.must(1, repo, "down").stderr, "stuck")
	mustWrite(t, filepath.Join(repo, "ok"), "", 0o644)
	s.must(0, repo, "down")
	if s.records() != 0 {
		t.Error("record kept after success")
	}
}

func TestDownForgetRunsNothing(t *testing.T) {
	s := newSandbox(t)
	_, wt := s.downSetup()
	contains(t, s.must(0, wt, "down", "--forget").stderr, "forgot")
	if exists(s.code("teardown")) || s.records() != 0 {
		t.Error("--forget ran hooks or kept the record")
	}
}

func TestDownDryRun(t *testing.T) {
	s := newSandbox(t)
	_, wt := s.downSetup()
	contains(t, s.must(0, wt, "down", "-n").stderr, "teardown")
	if exists(s.code("teardown")) || s.records() != 1 {
		t.Error("--dry-run changed something")
	}
}

func TestDownGoneWorktree(t *testing.T) {
	for name, remove := range map[string]func(s *sandbox, repo, wt string){
		"git worktree remove": func(s *sandbox, repo, wt string) { s.git(repo, "worktree", "remove", "--force", wt) },
		"rm -rf":              func(s *sandbox, repo, wt string) { os.RemoveAll(wt) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			repo, wt := s.downSetup()
			remove(s, repo, wt)
			s.must(0, repo, "down", "../auth")
			if read(t, s.code("setup")) != read(t, s.code("teardown")) {
				t.Error("teardown saw different values")
			}
			if got, want := read(t, s.code("where")), "1|"+shellPath(repo)+"|"+wt+"|teardown\n"; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
			if s.records() != 0 {
				t.Error("record kept")
			}
			contains(t, s.must(1, repo, "down", "../auth").stderr, "not a git worktree")
		})
	}
}

func TestDownGoneWorktreeInsideMainCheckout(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardown]]\ncommands = ['echo $RIG_BRANCH >> $RIG_REPO_DIR/../torn']", nil)
	s.must(0, repo, "up")
	wt := filepath.Join(repo, ".trees", "auth")
	s.git(repo, "worktree", "add", "-q", "-b", "feat/auth", wt)
	s.must(0, wt, "up")
	s.git(repo, "worktree", "remove", "--force", wt)
	mustMkdir(t, wt) // now just a folder in the main checkout
	s.must(0, repo, "down", wt)
	if got := read(t, s.code("torn")); got != "feat/auth\n" {
		t.Errorf("tore down %q, want only feat/auth", got)
	}
}

func TestDownWhenRepoIsGoneToo(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardown]]\ncommands = ['pwd > ran']", nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	os.RemoveAll(wt)
	os.RemoveAll(repo)
	s.must(0, s.home, "down", wt)
	contains(t, read(t, filepath.Join(s.configDir("app"), "ran")), shellPath(s.configDir("app")))
}

func TestGoneWorktreeWithoutTeardownIsForgotten(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardown]]\nconditions = { if_branch_matches = 'other' }\ncommands = ['true']", nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	os.RemoveAll(wt)
	contains(t, s.must(0, repo, "down").stderr, "nothing to")
	if s.records() != 0 {
		t.Error("record kept")
	}
}

func TestGoneWorktreeIsKeptWhenConfigIsUnreadable(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("", nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	os.RemoveAll(wt)
	s.config("broken = ", nil)
	s.must(1, repo, "down", wt)
	if s.records() != 1 {
		t.Error("record was dropped")
	}
	s.must(0, repo, "down", "--forget", wt)
	if s.records() != 0 {
		t.Error("--forget must work without a readable config")
	}
}

func TestDownWithoutConfig(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	contains(t, s.must(0, repo, "down").stderr, "nothing to do", "no config for this repo", "rig init")
	if r := s.must(0, repo, "down", "--quiet"); r.stderr != "" {
		t.Errorf("stderr = %q, want silence", r.stderr)
	}
	contains(t, s.must(1, repo, "down", "--strict").stderr, "no config for this repo", "rig init")
}

func TestDownFailsIfConfigDisappearedAfterSetup(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("", nil)
	s.must(0, repo, "up")
	if err := os.RemoveAll(s.configDir("app")); err != nil {
		t.Fatal(err)
	}
	contains(t, s.must(1, repo, "down").stderr, "no config for this repo")
	if s.records() != 1 {
		t.Error("record was dropped")
	}
}

func TestUpAfterForgottenTeardownIsSettled(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(reuseConfig, nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	s.git(repo, "worktree", "remove", "--force", wt)
	s.git(repo, "worktree", "add", "-q", "-b", "feat/other", wt)
	s.must(1, wt, "up")
	s.must(0, wt, "down")
	contains(t, read(t, s.code("teardowns")), "feat/auth")
	s.must(0, wt, "up")
}
