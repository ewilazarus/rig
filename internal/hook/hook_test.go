package hook

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ewilazarus/rig/internal/config"
)

func TestEnv(t *testing.T) {
	got := Env(Inputs{
		ID: "0a1b2c3d", Branch: "Feat/Néw_auth-2", Worktree: "/w/auth", RepoDir: "/code/app",
		CacheDir: "/cache/app",
		Config:   &config.Config{Dir: "/conf/app", Vars: map[string]string{"node-version": "22", "db": "dev"}},
		Vars:     map[string]string{"node.version": "24"}, Fingerprints: map[string]string{"py deps": "abc"},
	})
	want := map[string]string{
		"RIG_ID": "0a1b2c3d", "RIG_BRANCH": "Feat/Néw_auth-2",
		"RIG_BRANCH_SLUG": "feat-n-w-auth-2", "RIG_BRANCH_SNAKE": "feat_n_w_auth_2",
		"RIG_WORKTREE": "/w/auth", "RIG_REPO": "app", "RIG_REPO_DIR": "/code/app",
		"RIG_CONFIG_DIR": "/conf/app", "RIG_ASSETS_DIR": "/conf/app/assets", "RIG_BIN_DIR": "/conf/app/bin",
		"RIG_CACHE_DIR": "/cache/app", "RIG_VAR_NODE_VERSION": "24", "RIG_VAR_DB": "dev",
		"RIG_FINGERPRINT_PY_DEPS": "abc",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestFingerprints(t *testing.T) {
	dir := t.TempDir()
	put := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hash := func(files ...string) string {
		return Fingerprints(dir, []config.Fingerprint{{Name: "x", Files: files}})["x"]
	}
	put("a", "1")
	put("b", "2")
	base := hash("a", "b")
	if len(base) != 12 {
		t.Errorf("length = %d, want 12", len(base))
	}
	if hash("b", "a") != base {
		t.Error("order of files changed the fingerprint")
	}
	put("a", "changed")
	if hash("a", "b") == base {
		t.Error("changed content kept the fingerprint")
	}
	missing := hash("c")
	put("c", "")
	empty := hash("c")
	put("c", "NULL")
	if missing == empty || missing == hash("c") {
		t.Error("a missing file looks like an existing one")
	}
	put("ab", "c")
	put("a", "bc")
	if hash("a") == hash("ab") {
		t.Error("name and content run together")
	}
}

func TestSelect(t *testing.T) {
	groups := []config.HookGroup{
		{Commands: []string{"always", "  "}},
		{Commands: []string{"feat"}, Conditions: config.Conditions{IfBranchMatches: "feat/*"}},
		{Commands: []string{"any"}, Conditions: config.Conditions{IfBranchMatches: "*"}},
		{Commands: []string{"not main"}, Conditions: config.Conditions{IfBranchNotMatches: "main"}},
		{Commands: []string{"both"}, Conditions: config.Conditions{IfBranchMatches: "feat/*", IfBranchNotMatches: "*/wip"}},
	}
	for branch, want := range map[string][]string{
		"main":     {"always", "any"},
		"feat/a":   {"always", "feat", "any", "not main", "both"},
		"feat/wip": {"always", "feat", "any", "not main"},
		"":         {"always", "not main"}, // detached HEAD
	} {
		if got := Select(groups, branch); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", branch, got, want)
		}
	}
}

func newRunner(t *testing.T) *Runner {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	base := t.TempDir()
	r := &Runner{
		Dir: filepath.Join(base, "work tree"), BinDir: filepath.Join(base, "bin dir"),
		LogPath: filepath.Join(base, "logs", "x.log"), Env: map[string]string{"RIG_ID": "0a1b2c3d"},
	}
	for _, dir := range []string{r.Dir, r.BinDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func script(t *testing.T, r *Runner, name, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.BinDir, name), []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func output(t *testing.T, r *Runner, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestRunnerRunsCommandsAndScripts(t *testing.T) {
	t.Setenv("RIG_VAR_STALE", "from an outer rig")
	t.Setenv("GIT_DIR", "/elsewhere")
	r := newRunner(t)
	script(t, r, "my script", "#!/bin/sh\necho \"$RIG_EVENT $RIG_ID $RIG_CACHE_NAMESPACE\" > from-script\n", 0o755)
	var started, done []string
	r.OnStart = func(c string) { started = append(started, c) }
	r.OnDone = func(c string, _ time.Duration) { done = append(done, c) }

	inline := `echo "$RIG_EVENT|$RIG_CACHE_NAMESPACE|$RIG_VAR_STALE|$GIT_DIR|$PWD" > inline; echo to-log; echo err >&2`
	if err := r.Run(context.Background(), "setup", []string{"my script", inline}); err != nil {
		t.Fatal(err)
	}
	if got := output(t, r, "from-script"); got != "setup 0a1b2c3d my script" {
		t.Errorf("script saw %q", got)
	}
	if got := output(t, r, "inline"); !strings.HasPrefix(got, "setup||||") || !strings.HasSuffix(got, "/work tree") {
		t.Errorf("inline command saw %q", got)
	}
	log, err := os.ReadFile(r.LogPath)
	if err != nil || !strings.Contains(string(log), "to-log\nerr\n") {
		t.Errorf("log = %q, %v", log, err)
	}
	if want := []string{"my script", inline}; !reflect.DeepEqual(started, want) || !reflect.DeepEqual(done, want) {
		t.Errorf("started %v, done %v", started, done)
	}
}

func TestRunnerStopsAtFirstFailure(t *testing.T) {
	r := newRunner(t)
	err := r.Run(context.Background(), "setup", []string{
		"echo from the first hook", "i=1; while [ $i -le 30 ]; do echo line $i; i=$((i+1)); done; exit 3", "touch never"})
	failed, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "exit status 3") || failed.Event != "setup" || failed.LogPath != r.LogPath {
		t.Errorf("err = %+v", failed)
	}
	lines := strings.Split(failed.Tail, "\n")
	if len(lines) != 20 || lines[0] != "line 11" || lines[19] != "line 30" {
		t.Errorf("tail = %q", lines)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "never")); err == nil {
		t.Error("ran a hook after a failure")
	}
}

func TestRunnerReportsScriptThatIsNotExecutable(t *testing.T) {
	r := newRunner(t)
	script(t, r, "setup.sh", "#!/bin/sh\n", 0o644)
	if err := r.Run(context.Background(), "setup", []string{"setup.sh"}); err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Errorf("err = %v", err)
	}
}

func TestRunnerStreamsWhenAsked(t *testing.T) {
	r := newRunner(t)
	var out bytes.Buffer
	r.Stream = &out
	if err := r.Run(context.Background(), "setup", []string{"echo one", "echo two; exit 0"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "one\ntwo\n" {
		t.Errorf("streamed %q", out.String())
	}
}

func TestRunnerDoesNotWaitForBackgroundProcesses(t *testing.T) {
	r := newRunner(t)
	r.Stream = &bytes.Buffer{}
	start := time.Now()
	if err := r.Run(context.Background(), "setup", []string{"sleep 20 & echo $! > pid"}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("waited %v", took)
	}
	pid, _ := strconv.Atoi(output(t, r, "pid"))
	if !alive(pid) {
		t.Error("a background process must outlive its hook")
	}
	syscall.Kill(pid, syscall.SIGKILL)
}

func TestCancelStopsGrandchildren(t *testing.T) {
	r := newRunner(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for i := 0; i < 500; i++ {
			if b, _ := os.ReadFile(filepath.Join(r.Dir, "pid")); len(b) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	err := r.Run(ctx, "setup", []string{`sh -c 'trap "" TERM; echo $$ > pid; while :; do sleep 1; done' & wait`})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	pid, convErr := strconv.Atoi(output(t, r, "pid"))
	if convErr != nil {
		t.Fatal(convErr)
	}
	for i := 0; alive(pid); i++ {
		if i > 300 {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("grandchild survived")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }
