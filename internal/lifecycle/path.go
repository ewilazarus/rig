package lifecycle

import "path/filepath"

// realPath resolves symlinks in the part of path that exists, so that a
// deleted worktree can still be named the way git recorded it.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(realPath(parent), filepath.Base(path))
}
