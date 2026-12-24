package state

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ErrLocked means another rig is working on the same worktree.
var ErrLocked = errors.New("another rig is already working on this worktree")

// Lock takes the worktree's lock, or fails with ErrLocked if it is held. The
// system releases it if the process dies. Lock files are never deleted, since
// that would let two processes lock different files under one name.
func (s *Store) Lock(id string) (unlock func(), err error) {
	f, err := s.openLock(id)
	if err != nil {
		return nil, err
	}
	// Locked holds the lock for an instant, so one failure proves nothing.
	for range 5 {
		if err = flock(f, syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

// LockWait takes the lock called name, waiting for as long as it is held.
func (s *Store) LockWait(name string) (unlock func(), err error) {
	f, err := s.openLock(name)
	if err != nil {
		return nil, err
	}
	if err := flock(f, syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Locked reports whether a rig is working on the worktree right now.
func (s *Store) Locked(id string) bool {
	f, err := os.Open(s.lockPath(id))
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(flock(f, syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

func (s *Store) lockPath(name string) string {
	return filepath.Join(s.dir, "locks", name+".lock")
}

func (s *Store) openLock(name string) (*os.File, error) {
	path := s.lockPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
