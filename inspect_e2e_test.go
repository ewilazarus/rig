package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type view struct {
	Worktree            string   `json:"worktree"`
	Branch              string   `json:"branch"`
	State               string   `json:"state"`
	Error               string   `json:"error"`
	ChangedFingerprints []string `json:"changed_fingerprints"`
}

func decode[T any](t *testing.T, text string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v in:\n%s", err, text)
	}
	return v
}

func TestLsShowsEveryState(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[[hooks.on_setup]]
conditions = { if_branch_matches = "bad-setup" }
commands = ["false"]
[[hooks.on_setup]]
conditions = { if_branch_matches = "slow" }
commands = ["touch started; i=0; while test ! -e go && test $i -lt 300; do sleep 0.1; i=$((i+1)); done; touch ended"]
[[hooks.on_teardown]]
conditions = { if_branch_matches = "bad-teardown" }
commands = ["false"]
[[hooks.on_teardown]]
conditions = { if_branch_matches = "gone" }
commands = ["true"]
`, nil)
	want := map[string]string{
		"main": "ready", "fresh": "not set up", "bad-setup": "setup failed", "bad-teardown": "teardown failed",
		"gone": "gone, teardown never ran", "slow": "setting up",
	}
	s.must(0, repo, "up")
	trees := map[string]string{}
	for branch := range want {
		if branch != "main" {
			trees[branch] = s.worktree(repo, branch, branch)
		}
	}
	forgettable := s.worktree(repo, "forgettable", "forgettable")
	s.must(0, forgettable, "up")
	os.RemoveAll(forgettable)
	s.must(1, trees["bad-setup"], "up")
	s.must(0, trees["bad-teardown"], "up")
	s.must(1, trees["bad-teardown"], "down")
	s.must(0, trees["gone"], "up")
	os.RemoveAll(trees["gone"])
	slow := s.command(trees["slow"], "up")
	if err := slow.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, filepath.Join(trees["slow"], "started"))

	states := func() map[string]string {
		got := map[string]string{}
		for _, v := range decode[[]view](t, s.must(0, repo, "ls", "--json").stdout) {
			got[v.Branch] = v.State
		}
		return got
	}
	got := states()
	for branch, state := range want {
		if got[branch] != state {
			t.Errorf("%s is %q, want %q", branch, got[branch], state)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}
	out := s.must(0, trees["fresh"], "ls").stdout
	contains(t, out, "BRANCH", "PATH", "STATE", "~/code/app", "gone, teardown never ran")

	slow.Process.Kill()
	slow.Wait()
	if got := states()["slow"]; got != "setup failed" {
		t.Errorf("after a kill: %q, want setup failed", got)
	}
	contains(t, s.must(0, trees["slow"], "status").stdout, "interrupted")
	mustWrite(t, filepath.Join(trees["slow"], "go"), "", 0o644) // lets the orphaned hook end
	waitFor(t, filepath.Join(trees["slow"], "ended"))
	time.Sleep(200 * time.Millisecond) // Windows can't delete the folder until the hook has exited
}

func TestLsAll(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("", nil)
	s.must(0, repo, "up")
	r := s.must(0, s.home, "ls", "--all")
	contains(t, r.stdout, "REPO", "app", "ready")
	contains(t, s.must(1, s.home, "ls").stderr, "not a git worktree")
}

func TestLsJSONIsAlwaysAList(t *testing.T) {
	s := newSandbox(t)
	if got := strings.TrimSpace(s.must(0, s.home, "ls", "--all", "--json").stdout); got != "[]" {
		t.Errorf("got %q", got)
	}
}

func TestStatus(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	contains(t, s.must(0, repo, "status").stdout, "not set up")
	s.config(`
[[fingerprint]]
name = "deps"
files = ["tracked.txt"]
[[fingerprint]]
name = "same"
files = ["other.txt"]
[[hooks.on_setup]]
commands = ["test ! -e broken"]
`, nil)
	s.must(0, repo, "up")
	contains(t, s.must(0, repo, "status").stdout, "ready", repo, "main")
	mustWrite(t, filepath.Join(repo, "tracked.txt"), "changed", 0o644)
	got := decode[view](t, s.must(0, repo, "status", "--json").stdout)
	if len(got.ChangedFingerprints) != 1 || got.ChangedFingerprints[0] != "deps" || got.State != "ready" {
		t.Errorf("got %+v", got)
	}
	contains(t, s.must(0, repo, "status").stdout, "deps")

	mustWrite(t, filepath.Join(repo, "broken"), "", 0o644)
	s.must(1, repo, "up", "--force")
	contains(t, s.must(0, repo, "status").stdout, "setup failed", "exit status 1", ".log")
}

func TestEnv(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[vars]\ngreeting = \"it's here\"\n[[hooks.on_setup]]\ncommands = ['echo $RIG_ID > id']", nil)
	if out := s.must(0, repo, "env").stdout; strings.Contains(out, "RIG_ID=") || exists(filepath.Join(repo, ".git/rig-id")) {
		t.Errorf("env made up or created an ID:\n%s", out)
	}
	s.must(0, repo, "up", "-v", "x=1")
	out := s.must(0, repo, "env").stdout
	contains(t, out, "RIG_BRANCH=main\n", `RIG_VAR_GREETING='it'\''s here'`, "RIG_VAR_X=1\n",
		"RIG_ID="+read(t, filepath.Join(repo, "id")))
	vars := decode[map[string]string](t, s.must(0, repo, "env", "--json").stdout)
	if vars["RIG_VAR_GREETING"] != "it's here" || vars["RIG_WORKTREE"] != repo {
		t.Errorf("got %v", vars)
	}
}

func TestCache(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['one', 'two']", map[string]string{
		"bin/one": `#!/bin/sh
set -e
if rig cache exists k; then touch hit; exit 0; fi
if rig cache get k; then exit 9; fi
rig cache set k "a value"
rig cache set nested/k
rig cache get k > got
if rig cache set ../x 1; then exit 8; fi
`,
		"bin/two": "#!/bin/sh\nif rig cache exists k; then touch leaked; fi\n",
	})
	s.must(0, repo, "up")
	if got := read(t, filepath.Join(repo, "got")); got != "a value" {
		t.Errorf("got %q", got)
	}
	if exists(filepath.Join(repo, "leaked")) {
		t.Error("another script sees the key")
	}
	wt := s.worktree(repo, "auth", "feat/auth")
	s.must(0, wt, "up")
	if !exists(filepath.Join(wt, "hit")) {
		t.Error("the cache is not shared between worktrees")
	}
	contains(t, s.must(1, repo, "cache", "get", "k").stderr, "inside a hook script")
}
