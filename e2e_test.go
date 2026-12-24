package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for rig, so the end-to-end tests run
// the real program without a separate build step.
func TestMain(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "rig" {
		main()
		return
	}
	os.Exit(m.Run())
}

var rigName = map[bool]string{false: "rig", true: "rig.exe"}[runtime.GOOS == "windows"]

// sandbox is an isolated home directory with its own XDG folders.
type sandbox struct {
	t    *testing.T
	home string
	env  []string
}

type result struct {
	code           int
	stdout, stderr string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "bin")
	mustMkdir(t, bin)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Hooks call `rig` by name, so it has to be on PATH too.
	if err := os.Link(exe, filepath.Join(bin, rigName)); err != nil {
		content, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, rigName), content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &sandbox{t: t, home: home, env: append(windowsEnv(), []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"SHELL=/bin/sh",
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"XDG_STATE_HOME=" + filepath.Join(home, "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	}...)}
}

// windowsEnv returns the variables that Windows programs can't start without.
func windowsEnv() []string {
	var env []string
	for _, name := range []string{"SystemRoot", "SystemDrive", "ComSpec", "PATHEXT", "TEMP", "TMP", "ProgramFiles"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func (s *sandbox) command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(filepath.Join(s.home, "bin", rigName), args...)
	cmd.Dir = dir
	cmd.Env = s.env
	return cmd
}

func (s *sandbox) rig(dir string, args ...string) result {
	s.t.Helper()
	var out, errOut bytes.Buffer
	cmd := s.command(dir, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		s.t.Fatal(err)
	}
	return result{cmd.ProcessState.ExitCode(), out.String(), errOut.String()}
}

// must runs rig and fails the test unless it exits with code.
func (s *sandbox) must(code int, dir string, args ...string) result {
	s.t.Helper()
	r := s.rig(dir, args...)
	if r.code != code {
		s.t.Fatalf("rig %s: exit %d, want %d\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "), r.code, code, r.stdout, r.stderr)
	}
	return r
}

func (s *sandbox) git(dir string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = s.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// shellPath is how sh prints path.
func shellPath(path string) string {
	if volume := filepath.VolumeName(path); len(volume) == 2 {
		return "/" + strings.ToLower(volume[:1]) + filepath.ToSlash(path[2:])
	}
	return path
}

func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("on Windows, " + why)
	}
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	mustMkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func contains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestVersion(t *testing.T) {
	s := newSandbox(t)
	if r := s.must(0, s.home, "--version"); !strings.HasPrefix(r.stdout, "rig ") {
		t.Errorf("stdout = %q", r.stdout)
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	s := newSandbox(t)
	r := s.must(2, s.home, "explode")
	contains(t, r.stderr, "explode")
	if r.stdout != "" {
		t.Errorf("stdout = %q, want nothing", r.stdout)
	}
}

func TestHelpGroupsCommands(t *testing.T) {
	s := newSandbox(t)
	r := s.must(0, s.home, "--help")
	contains(t, r.stdout, "Lifecycle", "Inspect", "Configure", "For use inside hooks",
		"up ", "down ", "status ", "ls ", "env ", "init ", "edit ", "doctor ", "cache ",
		"--config", "--quiet", "--version")
}

func TestNoArgumentsShowsHelp(t *testing.T) {
	s := newSandbox(t)
	contains(t, s.must(0, s.home).stdout, "Lifecycle")
}
