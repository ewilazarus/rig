package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestMovedRepoKeepsItsRecord(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("remote = 'github.com/you/app'\n[[hooks.on_teardown]]\ncommands = ['true']", nil)
	s.git(repo, "remote", "add", "origin", "https://github.com/you/app")
	s.must(0, repo, "up")
	moved := s.code("moved")
	if err := os.Rename(repo, moved); err != nil {
		t.Fatal(err)
	}
	contains(t, s.must(0, moved, "ls").stdout, "ready")
	if out := s.must(0, moved, "ls", "--all").stdout; strings.Contains(out, "gone") || !strings.Contains(out, "~/code/moved") {
		t.Errorf("a moved repo is listed as gone:\n%s", out)
	}
}

func TestWorktreeMovedThenDeletedIsFoundAtItsLastPath(t *testing.T) {
	s := newSandbox(t)
	repo, wt := s.downSetup()
	moved := s.code("moved")
	s.git(repo, "worktree", "move", wt, moved)
	s.must(0, repo, "ls")
	s.git(repo, "worktree", "remove", "--force", moved)
	s.must(0, repo, "down", moved)
	if !exists(s.code("teardown")) {
		t.Error("teardown did not run")
	}
}

func TestClosingTheTerminalStopsHooks(t *testing.T) {
	skipOnWindows(t, "there is no hangup signal")
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['echo $$ > pid; touch started; sleep 20']", nil)
	cmd := s.command(repo, "up")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, filepath.Join(repo, "started"))
	cmd.Process.Signal(syscall.SIGHUP)
	cmd.Wait()
	if exec.Command("kill", "-0", strings.TrimSpace(read(t, filepath.Join(repo, "pid")))).Run() == nil {
		t.Error("the hook outlived the terminal")
	}
	contains(t, s.must(0, repo, "status").stdout, "setup failed")
}
