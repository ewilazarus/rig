package asset

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/state"
)

type fixture struct {
	t     *testing.T
	base  string
	repo  string
	cfg   *config.Config
	store *state.Store
	env   map[string]string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
	} {
		t.Setenv(k, v)
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		t: t, base: base, repo: filepath.Join(base, "app"),
		cfg:   &config.Config{Dir: filepath.Join(base, "conf")},
		store: state.New(filepath.Join(base, "state")),
		env:   map[string]string{"RIG_BRANCH": "main"},
	}
	f.put("app/tracked.txt", "original")
	f.put("app/conf/a", "original")
	f.git("init", "-q", "-b", "main")
	f.git("add", ".")
	f.git("commit", "-qm", "x")
	return f
}

func (f *fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) put(rel, content string) string {
	f.t.Helper()
	path := filepath.Join(f.base, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *fixture) get(rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.base, rel))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) has(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.base, rel))
	return err == nil
}

func (f *fixture) symlink(to, rel string) {
	f.t.Helper()
	if err := os.Symlink(to, filepath.Join(f.base, rel)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) apply() ([]Action, error) {
	f.t.Helper()
	ctx := context.Background()
	checkout, err := git.Open(ctx, f.repo)
	if err != nil {
		f.t.Fatal(err)
	}
	actions, err := Plan(ctx, f.cfg, checkout, f.env)
	if err != nil {
		return nil, err
	}
	return actions, Apply(ctx, f.store, checkout, actions, nil)
}

func (f *fixture) ok() []Action {
	f.t.Helper()
	actions, err := f.apply()
	if err != nil {
		f.t.Fatal(err)
	}
	return actions
}

func (f *fixture) fails(want string) {
	f.t.Helper()
	if _, err := f.apply(); err == nil || !strings.Contains(err.Error(), want) {
		f.t.Errorf("err = %v, want it to mention %q", err, want)
	}
}

func (f *fixture) clean() {
	f.t.Helper()
	if got := f.git("status", "--porcelain"); got != "" {
		f.t.Errorf("git status = %q, want clean", got)
	}
}

func TestLink(t *testing.T) {
	f := setup(t)
	source := f.put("conf/assets/env.shared", "A=1")
	f.cfg.Links = []config.Link{{Source: "env.shared", Target: "deep/er/.env"}}
	if a := f.ok(); a[0].Verb != Linked {
		t.Errorf("verb = %v", a[0].Verb)
	}
	if to, _ := os.Readlink(filepath.Join(f.repo, "deep/er/.env")); to != source {
		t.Errorf("links to %q", to)
	}
	f.clean()
	if a := f.ok(); a[0].Verb != Kept {
		t.Errorf("second run: verb = %v, want kept", a[0].Verb)
	}
}

func TestLinkRefusesExistingTargets(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/x", "asset")
	f.cfg.Links = []config.Link{{Source: "x", Target: "mine"}}
	f.put("app/mine", "mine")
	f.fails("already exists")
	os.Remove(filepath.Join(f.repo, "mine"))
	f.symlink("/elsewhere", "app/mine")
	f.fails("already exists")
	f.cfg.Links[0].Target = "tracked.txt"
	f.fails("override")
	if f.get("app/tracked.txt") != "original" {
		t.Error("tracked file changed")
	}
}

func TestLinkOverride(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/x", "asset")
	f.put("conf/assets/dir/a", "asset")
	f.cfg.Links = []config.Link{
		{Source: "x", Target: "tracked.txt", Override: true},
		{Source: "dir", Target: "conf", Override: true},
	}
	f.ok()
	if f.get("app/tracked.txt") != "asset" || f.get("app/conf/a") != "asset" {
		t.Error("targets were not replaced")
	}
	f.clean()
	f.ok()
}

func TestLinkOverrideKeepsUntrackedFolder(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/x", "asset")
	f.put("app/data/precious", "p")
	f.cfg.Links = []config.Link{{Source: "x", Target: "data", Override: true}}
	f.fails("folder")
	if !f.has("app/data/precious") {
		t.Error("deleted an untracked folder")
	}
}

func TestCopy(t *testing.T) {
	f := setup(t)
	source := f.put("conf/assets/run.sh", "one")
	if err := os.Chmod(source, 0o555); err != nil {
		t.Fatal(err)
	}
	f.cfg.Copies = []config.Copy{{Source: "run.sh", Target: "run.sh", Overwrite: true}}
	f.ok()
	info, err := os.Lstat(filepath.Join(f.repo, "run.sh"))
	if err != nil || runtime.GOOS != "windows" && info.Mode() != 0o555 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
	f.clean()
	f.ok() // replaces a read-only copy

	f.cfg.Copies[0].Overwrite = false
	os.Chmod(filepath.Join(f.repo, "run.sh"), 0o644)
	f.put("app/run.sh", "edited")
	if a := f.ok(); a[0].Verb != Kept || f.get("app/run.sh") != "edited" {
		t.Errorf("overwrite = false: %v, %q", a[0].Verb, f.get("app/run.sh"))
	}
	f.clean()
}

func TestCopyRefusals(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/x", "asset")
	f.put("conf/assets/dir/a", "asset")
	for _, tc := range []struct{ source, target, want string }{
		{"x", "tracked.txt", "override"},
		{"dir", "conf", "override"},
		{"missing", "y", "missing"},
		{"x", "conf", "folder"},
		{"dir", "tracked.txt", ""},
	} {
		f.cfg.Copies = []config.Copy{{Source: tc.source, Target: tc.target, Overwrite: true}}
		f.fails(tc.want)
	}
	f.symlink("/elsewhere", "app/link")
	f.cfg.Copies = []config.Copy{{Source: "x", Target: "link", Overwrite: true}}
	f.fails("symlink")
	f.clean2("link")
}

func (f *fixture) clean2(untracked string) {
	f.t.Helper()
	if got := f.git("status", "--porcelain"); got != "?? "+untracked {
		f.t.Errorf("git status = %q", got)
	}
}

func TestCopyOverride(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/x", "asset")
	f.cfg.Copies = []config.Copy{{Source: "x", Target: "tracked.txt", Override: true}}
	f.ok()
	if got := f.get("app/tracked.txt"); got != "asset" {
		t.Errorf("first run wrote %q", got)
	}
	f.clean()
	f.put("app/tracked.txt", "edited")
	f.ok()
	if got := f.get("app/tracked.txt"); got != "edited" {
		t.Errorf("overwrite = false lost an edit: %q", got)
	}
}

func TestCopyFolderMergesAndRenders(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/ide/plain.txt", "{{ .RIG_BRANCH }}")
	f.put("conf/assets/ide/sub/b.json.tmpl", `{"b": "{{ .RIG_BRANCH }}"}`)
	f.put("app/ide/mine", "mine")
	f.cfg.Copies = []config.Copy{{Source: "ide", Target: "ide", Overwrite: true}}
	f.ok()
	if f.get("app/ide/plain.txt") != "{{ .RIG_BRANCH }}" || f.get("app/ide/sub/b.json") != `{"b": "main"}` {
		t.Error("wrong content")
	}
	if f.has("app/ide/sub/b.json.tmpl") || f.get("app/ide/mine") != "mine" {
		t.Error("template suffix kept, or the user's file lost")
	}
	if got := f.git("status", "--porcelain", "-uall"); got != "?? ide/mine" {
		t.Errorf("status = %q: only rig's own files should be ignored", got)
	}
}

func TestTemplateErrorsWriteNothing(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/good", "x")
	f.put("conf/assets/bad.tmpl", "{{ .RIG_BRNCH }}")
	f.cfg.Links = []config.Link{{Source: "good", Target: "good"}}
	f.cfg.Copies = []config.Copy{{Source: "bad.tmpl", Target: "bad.tmpl", Overwrite: true}}
	before := f.exclude()
	f.fails("RIG_BRNCH")
	f.put("conf/assets/bad.tmpl", "{{ if }}")
	f.fails("bad.tmpl")
	if f.has("app/good") || f.has("app/bad.tmpl") || f.exclude() != before {
		t.Error("something was written despite the error")
	}
	f.put("conf/assets/bad.tmpl", "on {{ .RIG_BRANCH }}")
	f.ok()
	if got := f.get("app/bad.tmpl"); got != "on main" {
		t.Errorf("single file target must be used as written, rendered: %q", got)
	}
}

func (f *fixture) exclude() string {
	b, _ := os.ReadFile(filepath.Join(f.repo, ".git/info/exclude"))
	return string(b)
}

func TestExcludeBlock(t *testing.T) {
	f := setup(t)
	f.put("app/.git/info/exclude", "# mine\n*.log")
	f.put("conf/assets/x", "")
	odd := "a[1]* "
	if runtime.GOOS == "windows" {
		odd = "a[1] b" // it allows neither * nor a trailing space
	}
	f.cfg.Links = []config.Link{{Source: "x", Target: odd}, {Source: "x", Target: "sub/#b"}}
	f.ok()
	f.clean()
	f.put("app/other/sub/#b", "")
	if got := f.git("status", "--porcelain", "-uall"); got != "?? other/sub/#b" && got != `?? "other/sub/#b"` {
		t.Errorf("patterns are not anchored: %q", got)
	}
	first := f.exclude()
	f.ok()
	if f.exclude() != first {
		t.Errorf("second run changed the file:\n%s\n---\n%s", first, f.exclude())
	}
	if !strings.HasPrefix(first, "# mine\n*.log\n") {
		t.Errorf("user's lines were lost: %q", first)
	}
	f.cfg.Links = nil
	f.ok()
	if got := f.exclude(); got != "# mine\n*.log\n" {
		t.Errorf("after removing every link: %q", got)
	}
}

func TestExcludeFileIsCreated(t *testing.T) {
	f := setup(t)
	if err := os.RemoveAll(filepath.Join(f.repo, ".git/info")); err != nil {
		t.Fatal(err)
	}
	f.put("conf/assets/x", "")
	f.cfg.Links = []config.Link{{Source: "x", Target: "y"}}
	f.ok()
	f.clean()
}

func TestSymlinkedAssetsWork(t *testing.T) {
	f := setup(t)
	f.put("dotfiles/env", "from dotfiles")
	f.put("dotfiles/dir/a", "a")
	if err := os.MkdirAll(filepath.Join(f.base, "conf/assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.symlink(filepath.Join(f.base, "dotfiles/env"), "conf/assets/env")
	f.symlink(filepath.Join(f.base, "dotfiles/dir"), "conf/assets/dir")
	f.cfg.Links = []config.Link{{Source: "env", Target: "linked"}}
	f.cfg.Copies = []config.Copy{{Source: "env", Target: "copied"}, {Source: "dir", Target: "dir"}}
	f.ok()
	if f.get("app/linked") != "from dotfiles" || f.get("app/copied") != "from dotfiles" || f.get("app/dir/a") != "a" {
		t.Error("wrong content")
	}
}

func TestTargetThroughSymlinkOutOfTheWorktreeIsRefused(t *testing.T) {
	f := setup(t)
	f.put("conf/assets/x", "asset")
	f.put("outside/x", "precious")
	f.symlink(filepath.Join(f.base, "outside"), "app/out")
	f.cfg.Copies = []config.Copy{{Source: "x", Target: "out/x", Overwrite: true, Override: true}}
	f.fails("out/x")
	if f.get("outside/x") != "precious" {
		t.Error("wrote outside the worktree")
	}
}

func TestExcludeSurvivesConcurrentWriters(t *testing.T) {
	f := setup(t)
	f.put("app/.git/info/exclude", "# mine\n")
	checkout, err := git.Open(context.Background(), f.repo)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := updateExclude(f.store, checkout, []string{fmt.Sprintf("file%d", i)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := f.exclude()
	if strings.Count(got, "# mine\n") != 1 || strings.Count(got, excludeBegin) != 1 || strings.Count(got, excludeEnd) != 1 {
		t.Errorf("exclude file is damaged:\n%s", got)
	}
}
