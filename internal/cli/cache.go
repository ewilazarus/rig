package cli

import (
	"errors"
	"os"

	"github.com/ewilazarus/rig/internal/cache"
	"github.com/ewilazarus/rig/internal/hook"
)

type cacheCmd struct {
	Get    cacheGetCmd    `cmd:"" help:"Print a value. Exits 1 if there is none."`
	Set    cacheSetCmd    `cmd:"" help:"Store a value, or the current time if none is given."`
	Exists cacheExistsCmd `cmd:"" help:"Exit 0 if there is a value, 1 if not."`
}

type cacheGetCmd struct {
	Key string `arg:"" help:"Name of the value."`
}

type cacheSetCmd struct {
	Key   string  `arg:"" help:"Name of the value."`
	Value *string `arg:"" optional:"" help:"The value to store."`
}

type cacheExistsCmd struct {
	Key string `arg:"" help:"Name of the value."`
}

func openCache() (*cache.Cache, error) {
	dir, namespace := os.Getenv("RIG_CACHE_DIR"), os.Getenv(hook.CacheNamespaceVar)
	if dir == "" || namespace == "" {
		return nil, errors.New("rig cache only works inside a hook script from the config's bin folder")
	}
	return cache.New(dir, namespace), nil
}

func (c *cacheGetCmd) Run(s *session) error {
	store, err := openCache()
	if err != nil {
		return err
	}
	value, ok, err := store.Get(c.Key)
	if err != nil {
		return err
	}
	if !ok {
		return silentExit(exitFailure)
	}
	_, err = s.stdout.Write(value)
	return err
}

func (c *cacheSetCmd) Run(*session) error {
	store, err := openCache()
	if err != nil {
		return err
	}
	if c.Value == nil {
		return store.Set(c.Key, nil)
	}
	return store.Set(c.Key, []byte(*c.Value))
}

func (c *cacheExistsCmd) Run(*session) error {
	store, err := openCache()
	if err != nil {
		return err
	}
	ok, err := store.Exists(c.Key)
	if err == nil && !ok {
		return silentExit(exitFailure)
	}
	return err
}
