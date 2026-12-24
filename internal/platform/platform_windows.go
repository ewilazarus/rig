package platform

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

const (
	lockFailImmediately = 1
	lockExclusive       = 2

	errorLockViolation = syscall.Errno(33)
)

// Lock locks f until it is closed. Without wait it fails with ErrWouldBlock if
// the lock is held.
func Lock(f *os.File, mode LockMode, wait bool) error {
	var flags uintptr
	if mode == Exclusive {
		flags |= lockExclusive
	}
	if !wait {
		flags |= lockFailImmediately
	}
	var overlapped syscall.Overlapped
	ok, _, err := lockFileEx.Call(f.Fd(), flags, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	switch {
	case ok != 0:
		return nil
	case errors.Is(err, errorLockViolation):
		return ErrWouldBlock
	}
	return err
}

// Detach keeps Ctrl-C in the terminal from reaching cmd directly. rig stops it
// with StopTree instead.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// StopTree ends a process and its descendants. Windows has no way to ask
// console programs politely, so grace is not used.
func StopTree(pid int, exited <-chan error, _ time.Duration) {
	if exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run() != nil {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
	<-exited
}

// Executable reports whether a script can be run. Windows has no such mark.
func Executable(fs.FileInfo) bool { return true }

// Script prepares a script file to run. Programs and batch files run directly,
// and anything else is given to sh.
func Script(path string) (*exec.Cmd, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".bat", ".cmd":
		return exec.Command(path), nil
	case ".ps1":
		return exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path), nil
	}
	sh, err := Sh()
	if err != nil {
		return nil, err
	}
	return exec.Command(sh, filepath.ToSlash(path)), nil
}

// Shell prepares a command line to run in sh, so that a config works on every
// system. Git Bash sets SHELL to a path only it understands, so that is ignored.
func Shell(line string) (*exec.Cmd, error) {
	sh, err := Sh()
	if err != nil {
		return nil, err
	}
	return exec.Command(sh, "-c", line), nil
}

// Sh returns the path of a POSIX shell: one on PATH, or the one that comes with
// Git for Windows, which normally isn't.
func Sh() (string, error) {
	if sh, err := exec.LookPath("sh"); err == nil {
		return sh, nil
	}
	out, err := exec.Command("git", "--exec-path").Output()
	if err == nil {
		// <Git>\mingw64\libexec\git-core
		for dir := filepath.Clean(strings.TrimSpace(string(out))); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			sh := filepath.Join(dir, "bin", "sh.exe")
			if _, err := os.Stat(sh); err == nil {
				return sh, nil
			}
		}
	}
	return "", errors.New("no sh found; install Git for Windows")
}
