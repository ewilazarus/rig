// Package platform holds everything that differs between operating systems.
package platform

import "errors"

// ErrWouldBlock means somebody else holds a lock.
var ErrWouldBlock = errors.New("lock is held")

// LockMode says how to take a lock.
type LockMode int

const (
	Shared    LockMode = iota // several holders at once
	Exclusive                 // one holder
)
