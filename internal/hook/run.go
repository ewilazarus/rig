package hook

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ewilazarus/rig/internal/git"
)

const (
	tailLines   = 20
	killGrace   = 3 * time.Second
	followEvery = 50 * time.Millisecond
)

// Runner runs hook commands one after another.
type Runner struct {
	Dir     string            // where hooks start
	BinDir  string            // scripts that can be named as commands
	Env     map[string]string // added to the caller's environment
	LogPath string            // replaced by each Run
	Stream  io.Writer         // also receives output, if set

	OnStart func(command string)
	OnDone  func(command string, took time.Duration)
}

// Error is a hook that failed.
type Error struct {
	Event   string
	Command string
	Tail    string // the end of the hook's output
	LogPath string
	Err     error
}

func (e *Error) Error() string { return fmt.Sprintf("%s hook %q: %v", e.Event, e.Command, e.Err) }
func (e *Error) Unwrap() error { return e.Err }

// Run runs commands in order for event, stopping at the first failure.
func (r *Runner) Run(ctx context.Context, event string, commands []string) error {
	if err := os.MkdirAll(filepath.Dir(r.LogPath), 0o700); err != nil {
		return err
	}
	// Hooks write to the file directly. Through a pipe, a server they leave
	// running would keep rig waiting, or die once rig exits.
	log, err := os.OpenFile(r.LogPath, os.O_CREATE|os.O_TRUNC|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()

	for _, command := range commands {
		if r.OnStart != nil {
			r.OnStart(command)
		}
		fmt.Fprintf(log, "$ %s\n", command)
		start := time.Now()
		info, err := log.Stat()
		if err != nil {
			return err
		}
		if err := r.runOne(ctx, event, command, log, info.Size()); err != nil {
			return &Error{Event: event, Command: command, Tail: tail(log, info.Size()), LogPath: r.LogPath, Err: err}
		}
		if r.OnDone != nil {
			r.OnDone(command, time.Since(start))
		}
	}
	return nil
}

func (r *Runner) runOne(ctx context.Context, event, command string, log *os.File, offset int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd, namespace, err := r.command(command)
	if err != nil {
		return err
	}
	cmd.Dir = r.Dir
	cmd.Stdout, cmd.Stderr = log, log
	cmd.Env = append(outerEnv(), Sorted(r.Env)...)
	cmd.Env = append(cmd.Env, EventVar+"="+event)
	if namespace != "" {
		cmd.Env = append(cmd.Env, CacheNamespaceVar+"="+namespace)
	}
	// Its own session, so that cancelling reaches everything it started, and
	// so that a password prompt fails instead of waiting for nobody.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	follow := time.NewTicker(followEvery)
	defer follow.Stop()
	for {
		select {
		case err := <-exited:
			r.stream(log, &offset)
			return err
		case <-follow.C:
			r.stream(log, &offset)
		case <-ctx.Done():
			stopGroup(cmd.Process.Pid, exited)
			r.stream(log, &offset)
			return ctx.Err()
		}
	}
}

// command prepares a script from BinDir, or else a shell command line.
func (r *Runner) command(command string) (cmd *exec.Cmd, namespace string, err error) {
	if path, ok := Script(r.BinDir, command); ok {
		info, err := os.Stat(path)
		if err != nil {
			return nil, "", err
		}
		if info.Mode()&0o111 == 0 {
			return nil, "", fmt.Errorf("%s is not executable; run rig doctor --fix", path)
		}
		return exec.Command(path), command, nil
	}
	return exec.Command(cmp.Or(os.Getenv("SHELL"), "sh"), "-c", command), "", nil
}

// Script returns the file in binDir that command names, if there is one.
func Script(binDir, command string) (path string, ok bool) {
	if !filepath.IsLocal(command) {
		return "", false
	}
	path = filepath.Join(binDir, command)
	info, err := os.Stat(path)
	return path, err == nil && info.Mode().IsRegular()
}

// outerEnv is rig's own environment without what an outer rig or git put there
// for a different worktree.
func outerEnv() []string {
	return slices.DeleteFunc(git.Env(), func(kv string) bool {
		return strings.HasPrefix(kv, "RIG_") && !strings.HasPrefix(kv, "RIG_LOG=")
	})
}

// stopGroup asks the process group to stop, then forces whatever is left.
func stopGroup(pgid int, exited <-chan error) {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	deadline := time.Now().Add(killGrace)
	leaderExited := false
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			leaderExited = true
		case <-time.After(followEvery):
		}
		if leaderExited && syscall.Kill(-pgid, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	if !leaderExited {
		<-exited
	}
}

func (r *Runner) stream(log io.ReaderAt, offset *int64) {
	if r.Stream == nil {
		return
	}
	n, _ := io.Copy(r.Stream, io.NewSectionReader(log, *offset, 1<<62))
	*offset += n
}

func tail(log io.ReaderAt, offset int64) string {
	b, err := io.ReadAll(io.NewSectionReader(log, offset, 1<<62))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-tailLines):], "\n")
}
