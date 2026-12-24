// Package cache keeps small values that hook scripts store between runs.
package cache

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Cache is one script's part of a repo's cache, shared by all its worktrees.
type Cache struct{ dir string }

// New returns the cache for namespace under repoDir. Nothing is created until Set.
func New(repoDir, namespace string) *Cache {
	// Escaping keeps the script a/b out of the folder of the script a.
	return &Cache{dir: filepath.Join(repoDir, url.PathEscape(namespace))}
}

// Exists reports whether key has a value.
func (c *Cache) Exists(key string) (bool, error) {
	_, ok, err := c.Get(key)
	return ok, err
}

// Get returns the value of key. ok is false if there is none.
func (c *Cache) Get(key string) (value []byte, ok bool, err error) {
	if err := check(key); err != nil {
		return nil, false, err
	}
	root, err := os.OpenRoot(c.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	info, err := root.Stat(key)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	value, err = root.ReadFile(key)
	return value, err == nil, err
}

// Set stores value under key in one step. A nil value stores the current time.
func (c *Cache) Set(key string, value []byte) error {
	if err := check(key); err != nil {
		return err
	}
	if value == nil {
		value = []byte(time.Now().UTC().Format(time.RFC3339))
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(key), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(key), ".tmp-"+rand.Text())
	if err := root.WriteFile(tmp, value, 0o644); err != nil {
		return err
	}
	if err := root.Rename(tmp, key); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}

func check(key string) error {
	if !filepath.IsLocal(key) || filepath.Clean(key) == "." {
		return fmt.Errorf("cache key %q must be a plain relative path", key)
	}
	return nil
}
