//go:build unix

package platform

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Lock locks f until it is closed. Without wait it fails with ErrWouldBlock if
// the lock is held.
func Lock(f *os.File, mode LockMode, wait bool) error {
	how := syscall.LOCK_SH
	if mode == Exclusive {
		how = syscall.LOCK_EX
	}
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		err := syscall.Flock(int(f.Fd()), how)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return ErrWouldBlock
		}
		return err
	}
}

// Detach gives cmd its own session, so that StopTree reaches everything it
// starts, and so that a password prompt fails instead of waiting for nobody.
func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// StopTree asks a detached process and its descendants to stop, and forces
// whatever is left after grace. exited receives once the process itself ends.
func StopTree(pid int, exited <-chan error, grace time.Duration) {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	deadline := time.Now().Add(grace)
	leaderExited := false
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			leaderExited = true
		case <-time.After(20 * time.Millisecond):
		}
		if leaderExited && syscall.Kill(-pid, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	if !leaderExited {
		<-exited
	}
}

// Executable reports whether a script can be run.
func Executable(info fs.FileInfo) bool { return info.Mode()&0o111 != 0 }

// Script prepares a script file to run.
func Script(path string) (*exec.Cmd, error) { return exec.Command(path), nil }

// Shell prepares a command line to run in the user's shell.
func Shell(line string) (*exec.Cmd, error) {
	return exec.Command(cmp.Or(os.Getenv("SHELL"), "sh"), "-c", line), nil
}

// Sh returns the path of a POSIX shell.
func Sh() (string, error) { return exec.LookPath("sh") }
