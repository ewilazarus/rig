package state

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store { return New(filepath.Join(t.TempDir(), "rig")) }

func gitDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".git")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestRecordRoundTrip(t *testing.T) {
	s := newStore(t)
	if _, ok, err := s.Load("0a1b2c3d"); ok || err != nil {
		t.Fatalf("missing record: %v, %v", ok, err)
	}
	want := Record{
		ID: "0a1b2c3d", Worktree: "/w", GitDir: "/g", RepoDir: "/r", CommonDir: "/c", ConfigDir: "/conf",
		Status: Ready, Branch: "feat/a", As: "main", Vars: map[string]string{"token": "secret"},
		Fingerprints: map[string]string{"deps": "abc"},
		StartedAt:    time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC), FinishedAt: time.Date(2026, 12, 24, 1, 2, 4, 0, time.UTC),
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Load(want.ID)
	if err != nil || !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v, %v", got, ok, err)
	}
	info := must(os.Stat(filepath.Join(s.dir, "worktrees", want.ID+".json")))(t)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600: records can hold secrets", info.Mode())
	}
	if err := s.Delete(want.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(want.ID); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	if got := must(s.List())(t); len(got) != 0 {
		t.Errorf("List = %+v", got)
	}
}

func TestListKeepsGoodRecordsWhenOneIsDamaged(t *testing.T) {
	s := newStore(t)
	if err := s.Save(Record{ID: "0a1b2c3d", Status: Ready}); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"11111111": "{", "22222222": `{"schema": 99}`} {
		if err := os.WriteFile(filepath.Join(s.dir, "worktrees", name+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.List()
	if err == nil {
		t.Error("damage was not reported")
	}
	if len(got) != 1 || got[0].ID != "0a1b2c3d" {
		t.Errorf("got %+v", got)
	}
}

func TestClaimAgreesWhenRunTogether(t *testing.T) {
	s, dir := newStore(t), gitDir(t)
	ids := make([]string, 16)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() { ids[i], _ = s.Claim(dir) })
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("ids differ: %v", ids)
		}
	}
	left := must(os.ReadDir(dir))(t)
	if len(left) != 1 {
		t.Errorf("left temporary files behind: %v", left)
	}
}

func TestFindIgnoresRecordOfAnEarlierWorktreeAtTheSamePath(t *testing.T) {
	s, dir := newStore(t), gitDir(t)
	id := must(s.Claim(dir))(t)
	if err := s.Save(Record{ID: id, GitDir: dir, Worktree: filepath.Dir(dir), Status: Ready}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Find(dir); !ok || err != nil {
		t.Fatalf("own record not found: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Find(dir); ok {
		t.Error("a new worktree inherited the old one's record")
	}
	if must(s.Claim(dir))(t) == id {
		t.Error("a new worktree got the old ID")
	}
}

func TestCopiedCloneGetsItsOwnID(t *testing.T) {
	s, dir, copied := newStore(t), gitDir(t), gitDir(t)
	id := must(s.Claim(dir))(t)
	if err := s.Save(Record{ID: id, GitDir: dir, Worktree: filepath.Dir(dir)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copied, idFile), must(os.ReadFile(filepath.Join(dir, idFile)))(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Find(copied); ok || err != nil {
		t.Errorf("copy shares the original's record: %v, %v", ok, err)
	}
	if got := must(s.Claim(copied))(t); got == id {
		t.Error("copy shares the original's ID")
	}
	if got := must(s.Claim(dir))(t); got != id {
		t.Error("the original lost its ID")
	}
}

func TestDamagedIDIsReported(t *testing.T) {
	s, dir := newStore(t), gitDir(t)
	if err := os.WriteFile(filepath.Join(dir, idFile), []byte("../../x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim(dir); err == nil {
		t.Error("Claim accepted an unsafe ID")
	}
}

func TestRecordRoot(t *testing.T) {
	base := must(filepath.EvalSymlinks(t.TempDir()))(t)
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	repo, a, b := filepath.Join(base, "r"), filepath.Join(base, "a"), filepath.Join(base, "b")
	git(base, "init", "-q", repo)
	git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	git(repo, "worktree", "add", "-q", a)

	s := newStore(t)
	dir := filepath.Join(repo, ".git", "worktrees", "a")
	r := Record{ID: must(s.Claim(dir))(t), GitDir: dir, Worktree: a}
	check := func(when, want string) {
		t.Helper()
		root, live := r.Root()
		if root != cmpOr(want, a) || live != (want != "") {
			t.Errorf("%s: Root = %q, %v", when, root, live)
		}
	}
	check("created", a)
	git(repo, "worktree", "move", a, b)
	check("moved", b)
	if err := os.RemoveAll(b); err != nil {
		t.Fatal(err)
	}
	check("deleted by hand", "")
	git(repo, "worktree", "prune")
	check("pruned", "")

	main := Record{ID: must(s.Claim(filepath.Join(repo, ".git")))(t), GitDir: filepath.Join(repo, ".git"), Worktree: repo}
	if root, live := main.Root(); root != repo || !live {
		t.Errorf("main checkout: %q, %v", root, live)
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func TestLock(t *testing.T) {
	s := newStore(t)
	if s.Locked("0a1b2c3d") {
		t.Error("locked before anyone took it")
	}
	unlock := must(s.Lock("0a1b2c3d"))(t)
	if _, err := s.Lock("0a1b2c3d"); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock: %v", err)
	}
	if !s.Locked("0a1b2c3d") {
		t.Error("Locked = false while held")
	}
	must(s.Lock("11111111"))(t)()
	unlock()
	must(s.Lock("0a1b2c3d"))(t)()
}

func TestSameGitDirUnderAnotherNameIsNotACopy(t *testing.T) {
	s, dir := newStore(t), gitDir(t)
	id := must(s.Claim(dir))(t)
	if err := s.Save(Record{ID: id, GitDir: dir, Worktree: filepath.Dir(dir)}); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias") // stands in for ~/Code on a case-insensitive disk
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Claim(alias))(t); got != id {
		t.Error("the same worktree was given a second ID")
	}
}
