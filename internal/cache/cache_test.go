package cache

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestCache(t *testing.T) {
	dir := t.TempDir()
	c := New(filepath.Join(dir, "app"), "a/b")
	if ok, err := c.Exists("k"); ok || err != nil {
		t.Errorf("empty cache: %v, %v", ok, err)
	}
	if err := c.Set("deep/k", []byte("v\n")); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := c.Get("deep/k"); string(v) != "v\n" || !ok || err != nil {
		t.Errorf("Get = %q, %v, %v", v, ok, err)
	}
	if ok, err := c.Exists("deep"); ok || err != nil {
		t.Errorf("a folder counts as a key: %v, %v", ok, err)
	}
	if v, ok, _ := New(filepath.Join(dir, "app"), "a").Get("b/deep/k"); ok {
		t.Errorf("namespace a sees into a/b: %q", v)
	}
	if err := c.Set("stamp", nil); err != nil {
		t.Fatal(err)
	}
	v, _, _ := c.Get("stamp")
	if _, err := time.Parse(time.RFC3339, string(v)); err != nil {
		t.Errorf("default value %q is not a timestamp", v)
	}
}

func TestCacheRejectsUnsafeKeys(t *testing.T) {
	dir := t.TempDir()
	c := New(dir, "ns")
	for _, key := range []string{"", ".", "..", "../x", "/x", "a/../../x"} {
		if err := c.Set(key, []byte("v")); err == nil {
			t.Errorf("Set(%q) was accepted", key)
		}
		if _, _, err := c.Get(key); err == nil {
			t.Errorf("Get(%q) was accepted", key)
		}
	}
	if err := c.Set("ok", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(dir, "ns", "out")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Get("out/hosts"); err == nil {
		t.Error("followed a link out of the cache")
	}
}

func TestCacheConcurrentSet(t *testing.T) {
	c := New(t.TempDir(), "ns")
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := c.Set("k", []byte("whole")); err != nil {
				t.Error(err)
			}
			if v, ok, err := c.Get("k"); string(v) != "whole" || !ok || err != nil {
				t.Errorf("Get = %q, %v, %v", v, ok, err)
			}
		})
	}
	wg.Wait()
}
