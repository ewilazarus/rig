package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitFor(t *testing.T, path string) {
	t.Helper()
	for range 1000 {
		if exists(path) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", path)
}

func TestUpMakesReadyOnce(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[vars]
port = 3000
[[link]]
source = "env"
target = ".env"
[[copy]]
source = "conf.tmpl"
target = "conf.yaml"
[[hooks.on_setup]]
commands = ["echo $RIG_BRANCH $RIG_VAR_PORT $RIG_VAR_X >> ran", "noisy"]
`, map[string]string{
		"assets/env": "A=1", "assets/conf.tmpl": "b: {{ .RIG_BRANCH }} {{ .RIG_VAR_PORT }}",
		"bin/noisy": "#!/bin/sh\necho hidden output\n",
	})
	wt := s.worktree(repo, "auth", "feat/auth")
	mustMkdir(t, filepath.Join(wt, "sub"))

	r := s.must(0, filepath.Join(wt, "sub"), "up", "-v", "x=a=b;c,d")
	contains(t, r.stderr, "linked", ".env", "copied", "conf.yaml", "noisy", "ready")
	if r.stdout != "" || strings.Contains(r.stderr, "hidden output") {
		t.Errorf("unexpected output: %q, %q", r.stdout, r.stderr)
	}
	if got := read(t, filepath.Join(wt, "conf.yaml")); got != "b: feat/auth 3000" {
		t.Errorf("template = %q", got)
	}
	if got := read(t, filepath.Join(wt, "ran")); got != "feat/auth 3000 a=b;c,d\n" {
		t.Errorf("hook saw %q", got)
	}

	contains(t, s.must(0, repo, "up", wt).stderr, "already ready", "--force")
	if got := read(t, filepath.Join(wt, "ran")); strings.Count(got, "\n") != 1 {
		t.Error("hooks ran again on a ready worktree")
	}
	if exists(filepath.Join(repo, ".env")) {
		t.Error("the main checkout was touched")
	}
}

func TestUpForce(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[[copy]]
source = "a"
target = "a"
[[copy]]
source = "b"
target = "b"
overwrite = false
[[hooks.on_setup]]
commands = ["echo x >> ran"]
`, map[string]string{"assets/a": "asset", "assets/b": "asset"})
	s.must(0, repo, "up")
	mustWrite(t, filepath.Join(repo, "a"), "edited", 0o644)
	mustWrite(t, filepath.Join(repo, "b"), "edited", 0o644)
	s.must(0, repo, "up", "--force")
	if a, b := read(t, filepath.Join(repo, "a")), read(t, filepath.Join(repo, "b")); a != "asset" || b != "edited" {
		t.Errorf("a = %q, b = %q", a, b)
	}
	if read(t, filepath.Join(repo, "ran")) != "x\nx\n" {
		t.Error("--force did not rerun hooks")
	}
}

func TestUpFailureThenRetry(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[[hooks.on_setup]]
commands = ["echo why it broke; test -e fixed", "touch second"]
`, nil)
	r := s.must(1, repo, "up")
	contains(t, r.stderr, "why it broke", "exit status 1", ".log")
	if exists(filepath.Join(repo, "second")) {
		t.Error("kept going after a failure")
	}
	mustWrite(t, filepath.Join(repo, "fixed"), "", 0o644)
	contains(t, s.must(0, repo, "up").stderr, "ready")
	if !exists(filepath.Join(repo, "second")) {
		t.Error("retry did not finish setup")
	}
}

func TestUpKilledIsRetried(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['touch started; i=0; while test ! -e go && test $i -lt 300; do sleep 0.1; i=$((i+1)); done']", nil)
	cmd := s.command(repo, "up")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, filepath.Join(repo, "started"))

	r := s.must(75, repo, "up")
	contains(t, r.stderr, "already working")

	cmd.Process.Kill()
	cmd.Wait()
	mustWrite(t, filepath.Join(repo, "go"), "", 0o644)
	contains(t, s.must(0, repo, "up").stderr, "ready")
}

func TestUpInterruptedStopsHookAndRecordsFailure(t *testing.T) {
	skipOnWindows(t, "one process cannot send another Ctrl-C")
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['echo $$ > pid; touch started; sleep 30']", nil)
	cmd := s.command(repo, "up")
	var errOut strings.Builder
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, filepath.Join(repo, "started"))
	cmd.Process.Signal(os.Interrupt)
	cmd.Wait()
	if cmd.ProcessState.ExitCode() != 1 {
		t.Errorf("exit = %d", cmd.ProcessState.ExitCode())
	}
	contains(t, errOut.String(), "interrupted")
	pid := strings.TrimSpace(read(t, filepath.Join(repo, "pid")))
	if exec.Command("kill", "-0", pid).Run() == nil {
		t.Error("the hook is still running")
	}
}

func TestUpDryRunChangesNothing(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[[link]]
source = "env"
target = ".env"
[[hooks.on_setup]]
commands = ["touch ran"]
`, map[string]string{"assets/env": ""})
	contains(t, s.must(0, repo, "up", "-n").stderr, ".env", "touch ran")
	if exists(filepath.Join(repo, ".env")) || exists(filepath.Join(repo, "ran")) ||
		exists(filepath.Join(repo, ".git", "rig-id")) || exists(filepath.Join(s.home, "state", "rig", "worktrees")) {
		t.Error("--dry-run changed something")
	}
}

func TestUpWithoutConfig(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	contains(t, s.must(0, repo, "up").stderr, "nothing to do", "no config for this repo", "rig init")
	if r := s.must(0, repo, "up", "--quiet"); r.stderr != "" {
		t.Errorf("stderr = %q, want silence", r.stderr)
	}
	contains(t, s.must(1, repo, "up", "--strict").stderr, "no config for this repo", "rig init")
	contains(t, s.must(1, s.home, "up").stderr, "not a git worktree")
}

func TestUpBrokenConfigWritesNothing(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardwon]]\ncommands = ['x']", nil)
	contains(t, s.must(1, repo, "up").stderr, "on_teardwon")
}

func TestUpUsageErrors(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("", nil)
	s.must(1, repo, "up", "-v", "novalue")
	s.must(2, repo, "up", "--nope")
}

func TestUpAsAffectsConditionsOnly(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[[hooks.on_setup]]
conditions = { if_branch_matches = "me/*" }
commands = ["echo $RIG_BRANCH > ran"]
`, nil)
	s.must(0, repo, "up", "--as", "me/x")
	if got := read(t, filepath.Join(repo, "ran")); got != "main\n" {
		t.Errorf("got %q", got)
	}
}

func TestUpVerboseStreams(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['echo visible output']", nil)
	contains(t, s.must(0, repo, "up", "--verbose").stderr, "\nvisible output\n")
}

func TestUpQuiet(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['true']", nil)
	if r := s.must(0, repo, "-q", "up"); r.stderr != "" {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestUpFromGitHook(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['git rev-parse --show-toplevel > top']", nil)
	mustWrite(t, filepath.Join(repo, ".git", "hooks", "post-checkout"), "#!/bin/sh\nexec rig up\n", 0o755)
	wt := s.worktree(repo, "auth", "feat/auth")
	if got := filepath.FromSlash(strings.TrimSpace(read(t, filepath.Join(wt, "top")))); got != wt {
		t.Errorf("hook ran for %q, want %q", got, wt)
	}
}

const reuseConfig = `
[[hooks.on_setup]]
commands = ["echo $RIG_ID $RIG_BRANCH >> ../setups"]
[[hooks.on_teardown]]
commands = ["echo $RIG_ID $RIG_BRANCH >> ` + "$RIG_REPO_DIR" + `/../teardowns"]
`

func TestUpReusedPathSameBranchTakesOver(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(reuseConfig, nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	s.git(repo, "worktree", "remove", "--force", wt)
	s.git(repo, "worktree", "add", "-q", wt, "feat/auth")
	contains(t, s.must(0, wt, "up").stderr, "setup")
	lines := strings.Split(strings.TrimSpace(read(t, filepath.Join(s.home, "code", "setups"))), "\n")
	if len(lines) != 2 || lines[0] != lines[1] {
		t.Errorf("setups = %q: want two runs with one ID, so teardown finds what the first created", lines)
	}
	if exists(filepath.Join(s.home, "code", "teardowns")) {
		t.Error("teardown ran")
	}
}

func TestUpReusedPathOtherBranchAsksForTeardown(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(reuseConfig, nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	s.git(repo, "worktree", "remove", "--force", wt)
	s.git(repo, "worktree", "add", "-q", "-b", "feat/other", wt)
	contains(t, s.must(1, wt, "up").stderr, "feat/auth", "rig down")
}

func TestUpReusedPathWithoutTeardownHooks(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['touch ran']", nil)
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	s.git(repo, "worktree", "remove", "--force", wt)
	s.git(repo, "worktree", "add", "-q", "-b", "feat/other", wt)
	s.must(0, wt, "up")
	if !exists(filepath.Join(wt, "ran")) {
		t.Error("a new worktree at an old path was taken for ready")
	}
}
