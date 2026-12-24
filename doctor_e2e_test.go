package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type finding struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	Fixed   bool   `json:"fixed"`
}

func TestDoctorHealthy(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config(`
[[copy]]
source = "a.tmpl"
target = "a"
[[link]]
source = "dir/used"
target = "b"
[[hooks.on_setup]]
commands = ["go", "echo inline"]
`, map[string]string{"assets/a.tmpl": "{{ .RIG_ID }}", "assets/dir/used": "", "assets/.gitkeep": "", "bin/go": "#!/bin/sh\n"})
	contains(t, s.must(0, repo, "doctor").stderr, "healthy")
	if got := strings.TrimSpace(s.must(0, repo, "doctor", "--json").stdout); got != "[]" {
		t.Errorf("json = %q", got)
	}
}

func TestDoctorFindings(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		files  map[string]string
		level  string
		want   string
	}{
		"invalid config":   {"[[link]]\nsource = 'a'\ntarget = '../a'", nil, "error", "../a"},
		"missing link":     {"[[link]]\nsource = 'nope'\ntarget = 'a'", nil, "error", "nope"},
		"missing copy":     {"[[copy]]\nsource = 'nope'\ntarget = 'a'", nil, "error", "nope"},
		"template error":   {"[[copy]]\nsource = 'x.tmpl'\ntarget = 'a'", map[string]string{"assets/x.tmpl": "{{ .RIG_NOPE }}"}, "error", "RIG_NOPE"},
		"unused asset":     {"", map[string]string{"assets/dir/old": ""}, "warning", "assets/dir/old"},
		"unused script":    {"", map[string]string{"bin/old": ""}, "warning", "bin/old"},
		"empty hook group": {"[[hooks.on_setup]]\ncommands = [' ']", nil, "warning", "on_setup"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			repo := s.repo()
			s.config(tc.config, tc.files)
			code := 0
			if tc.level == "error" {
				code = 1
			}
			got := decode[[]finding](t, s.must(code, repo, "doctor", "--json").stdout)
			if len(got) != 1 || got[0].Level != tc.level || !strings.Contains(filepath.ToSlash(got[0].Message), tc.want) {
				t.Errorf("got %+v", got)
			}
			contains(t, filepath.ToSlash(s.must(code, repo, "doctor").stderr), tc.want)
			// Nothing here can be fixed, least of all by deleting a file.
			s.must(code, repo, "doctor", "--fix")
			for file := range tc.files {
				if !exists(filepath.Join(s.configDir("app"), file)) {
					t.Errorf("--fix deleted %s", file)
				}
			}
		})
	}
}

func TestDoctorFixesScriptMode(t *testing.T) {
	skipOnWindows(t, "every script counts as executable")
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_setup]]\ncommands = ['go']", map[string]string{"bin/go": "#!/bin/sh\ntouch ran\n"})
	script := filepath.Join(s.configDir("app"), "bin", "go")
	if err := os.Chmod(script, 0o640); err != nil {
		t.Fatal(err)
	}
	contains(t, s.must(0, repo, "doctor").stderr, "not executable", "--fix")
	contains(t, s.must(0, repo, "doctor", "--fix").stderr, "fixed")
	info, err := os.Stat(script)
	if err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("mode = %v, %v: only those who can read it should be able to run it", info.Mode(), err)
	}
	s.must(0, repo, "up")
}

func TestDoctorRecords(t *testing.T) {
	s := newSandbox(t)
	repo := s.repo()
	s.config("[[hooks.on_teardown]]\nconditions = { if_branch_matches = 'keep' }\ncommands = ['true']", nil)
	for _, name := range []string{"keep", "drop"} {
		wt := s.worktree(repo, name, name)
		s.must(0, wt, "up")
		os.RemoveAll(wt)
	}
	mustWrite(t, filepath.Join(s.home, "state/rig/worktrees/damaged0.json"), "{", 0o600)

	contains(t, s.must(0, repo, "doctor").stderr, s.code("keep"), s.code("drop"), "damaged0.json")
	if s.records() != 3 {
		t.Error("doctor changed records without --fix")
	}
	s.must(0, repo, "doctor", "--fix")
	if s.records() != 2 {
		t.Errorf("%d records left, want the pending and the damaged one", s.records())
	}
}
