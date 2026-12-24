package state

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/ewilazarus/rig/internal/platform"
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
		if err = platform.Lock(f, platform.Exclusive, false); !errors.Is(err, platform.ErrWouldBlock) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		f.Close()
		if errors.Is(err, platform.ErrWouldBlock) {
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
	if err := platform.Lock(f, platform.Exclusive, true); err != nil {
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
	return errors.Is(platform.Lock(f, platform.Shared, false), platform.ErrWouldBlock)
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
