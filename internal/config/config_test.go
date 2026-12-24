package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, dir, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad(t *testing.T) {
	dir := write(t, t.TempDir(), `
version = 1
remote  = "github.com/you/app"
[vars]
node-version = "22"
port = 3000
[[link]]
source = "env.shared"
target = ".env"
override = true
[[copy]]
source = "a.tmpl"
target = "conf//a"
[[copy]]
source = "b"
target = "b"
overwrite = false
[[fingerprint]]
name = "deps"
files = ["uv.lock"]
[[hooks.on_setup]]
commands = ["uv sync", "start_db"]
[[hooks.on_teardown]]
conditions = { if_branch_matches = "feat/*", if_branch_not_matches = "main" }
commands = ["stop"]
`)
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := &Config{
		Dir: dir, Version: 1, Remote: "github.com/you/app",
		Vars:  map[string]string{"node-version": "22", "port": "3000"},
		Links: []Link{{Source: "env.shared", Target: ".env", Override: true}},
		Copies: []Copy{
			{Source: "a.tmpl", Target: "conf/a", Overwrite: true},
			{Source: "b", Target: "b", Overwrite: false},
		},
		Fingerprints: []Fingerprint{{Name: "deps", Files: []string{"uv.lock"}}},
		Hooks: Hooks{
			OnSetup: []HookGroup{{Commands: []string{"uv sync", "start_db"}}},
			OnTeardown: []HookGroup{{
				Commands:   []string{"stop"},
				Conditions: Conditions{IfBranchMatches: "feat/*", IfBranchNotMatches: "main"},
			}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"bad toml":              {"version = ", "rig.toml"},
		"newer version":         {"version = 2", "version 2"},
		"missing version":       {"", "version"},
		"misspelt hook":         {"version = 1\n[[hooks.on_teardwon]]\ncommands = ['x']", "hooks.on_teardwon"},
		"misspelt condition":    {"version = 1\n[[hooks.on_setup]]\nconditions = { if_branch = 'x' }\ncommands = ['x']", "if_branch"},
		"old attach hook":       {"version = 1\n[[hooks.on_attach]]\ncommands = ['x']", "on_attach"},
		"escaping target":       {"version = 1\n[[link]]\nsource = 'a'\ntarget = '../a'", "../a"},
		"absolute target":       {"version = 1\n[[copy]]\nsource = 'a'\ntarget = '/etc/a'", "/etc/a"},
		"escaping source":       {"version = 1\n[[copy]]\nsource = '../a'\ntarget = 'a'", "../a"},
		"whole worktree":        {"version = 1\n[[copy]]\nsource = 'a'\ntarget = '.'", "target"},
		"empty source":          {"version = 1\n[[copy]]\ntarget = 'a'", "source"},
		"git directory":         {"version = 1\n[[copy]]\nsource = 'a'\ntarget = '.git/config'", ".git"},
		"same target":           {"version = 1\n[[link]]\nsource = 'a'\ntarget = 'x'\n[[copy]]\nsource = 'b'\ntarget = './x'", "x"},
		"nested target":         {"version = 1\n[[link]]\nsource = 'a'\ntarget = 'x'\n[[copy]]\nsource = 'b'\ntarget = 'x/y'", "x/y"},
		"colliding vars":        {"version = 1\n[vars]\na-b = '1'\na_b = '2'", "RIG_VAR_A_B"},
		"list var":              {"version = 1\n[vars]\na = ['1']", "vars.a"},
		"colliding prints":      {"version = 1\n[[fingerprint]]\nname = 'a-b'\n[[fingerprint]]\nname = 'a.b'", "RIG_FINGERPRINT_A_B"},
		"unnamed fingerprint":   {"version = 1\n[[fingerprint]]\nfiles = ['a']", "name"},
		"escaping print file":   {"version = 1\n[[fingerprint]]\nname = 'a'\nfiles = ['../a']", "../a"},
		"old algorithm setting": {"version = 1\n[[fingerprint]]\nname = 'a'\nalgorithm = 'md5'", "algorithm"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, t.TempDir(), tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(write(t, t.TempDir(), "version = 1\nnope = 1\n[[link]]\nsource = 'a'\ntarget = '../a'"))
	if err == nil || !strings.Contains(err.Error(), "nope") || !strings.Contains(err.Error(), "../a") {
		t.Errorf("err = %v", err)
	}
}

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		pattern, branch string
		want            bool
	}{
		{"main", "main", true},
		{"main", "main2", false},
		{"gabriel/*", "gabriel/a", true},
		{"gabriel/*", "gabriel/a/b", true},
		{"gabriel/*", "gabriel", false},
		{"*", "", true},
		{"*/fix-*-x", "a/b/fix-1-2-x", true},
		{"v?", "v1", true},
		{"v?", "v12", false},
		{"v[0-9]", "v5", true},
		{"v[!0-9]", "v5", false},
		{"v[!0-9]", "vx", true},
		{"v[]a]", "v]", true},
		{"v[", "v[", true},
		{"né?", "néé", true},
		{"MAIN", "main", false},
	} {
		if got := Match(tc.pattern, tc.branch); got != tc.want {
			t.Errorf("Match(%q, %q) = %v", tc.pattern, tc.branch, got)
		}
	}
}

func TestNormalizeRemote(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:you/app.git":              "github.com/you/app",
		"github.com:you/app":                      "github.com/you/app",
		"https://github.com/you/app":              "github.com/you/app",
		"https://user:secret@GitHub.com/you/app/": "github.com/you/app",
		"ssh://git@git.example.com:2222/you/app":  "git.example.com/you/app",
		"github.com/you/app":                      "github.com/you/app",
		"/srv/git/app.git":                        "/srv/git/app",
		"file:///srv/git/app.git":                 "/srv/git/app",
		"":                                        "",
	} {
		if got := NormalizeRemote(url); got != want {
			t.Errorf("NormalizeRemote(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestRepoName(t *testing.T) {
	for _, tc := range []struct{ origin, repoDir, want string }{
		{"git@github.com:you/app.git", "/code/other", "app"},
		{"", "/code/other", "other"},
		{"", "/code/other.git", "other"},
	} {
		if got := RepoName(tc.origin, tc.repoDir); got != tc.want {
			t.Errorf("RepoName(%q, %q) = %q", tc.origin, tc.repoDir, got)
		}
	}
}

func TestLocate(t *testing.T) {
	home := t.TempDir()
	byRemote := write(t, filepath.Join(home, "work"), "version = 1\nremote = 'https://github.com/you/app'")
	byName := write(t, filepath.Join(home, "local"), "version = 1")
	broken := write(t, filepath.Join(home, "broken"), "version = ")
	write(t, filepath.Join(home, "taken"), "version = 1\nremote = 'github.com/someone/taken'")
	if err := os.MkdirAll(filepath.Join(home, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ name, origin, repoDir, want string }{
		{"remote in another form", "git@github.com:you/app.git", "/code/x", byRemote},
		{"directory name", "", "/code/local", byName},
		{"origin name", "git@github.com:you/local.git", "/code/x", byName},
		{"broken config is still found by name", "", "/code/broken", broken},
	} {
		if got, err := Locate(home, tc.origin, tc.repoDir); err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v", tc.name, got, err)
		}
	}
	for _, tc := range []struct{ name, origin, repoDir string }{
		{"same name, other remote", "git@github.com:you/taken.git", "/code/taken"},
		{"no origin, config has remote", "", "/code/taken"},
		{"folder without a config", "", "/code/empty"},
		{"unknown", "", "/code/nope"},
	} {
		if got, err := Locate(home, tc.origin, tc.repoDir); !errors.Is(err, ErrNoConfig) {
			t.Errorf("%s: got %q, %v; want ErrNoConfig", tc.name, got, err)
		}
	}
	if _, err := Locate(filepath.Join(home, "missing"), "", "/code/x"); !errors.Is(err, ErrNoConfig) {
		t.Errorf("no config home: %v", err)
	}

	write(t, filepath.Join(home, "work2"), "version = 1\nremote = 'github.com/you/app'")
	_, err := Locate(home, "git@github.com:you/app.git", "/code/x")
	if err == nil || errors.Is(err, ErrNoConfig) || !strings.Contains(err.Error(), "work2") {
		t.Errorf("duplicate remote: %v", err)
	}
}

func TestLocateFollowsSymlinkedConfig(t *testing.T) {
	home, dotfiles := t.TempDir(), t.TempDir()
	write(t, dotfiles, "version = 1\nremote = 'github.com/you/app'")
	link := filepath.Join(home, "app")
	if err := os.Symlink(dotfiles, link); err != nil {
		t.Fatal(err)
	}
	if got, err := Locate(home, "https://github.com/you/app", "/x"); err != nil || got != link {
		t.Errorf("got %q, %v", got, err)
	}
}
