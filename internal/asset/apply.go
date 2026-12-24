package asset

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/state"
)

// Apply carries out planned actions, calling report after each if it is set.
func Apply(ctx context.Context, store *state.Store, checkout git.Checkout, actions []Action, report func(Action)) error {
	root, err := os.OpenRoot(checkout.Root)
	if err != nil {
		return err
	}
	defer root.Close()

	// Ignore the files first, so that a failure can't leave them in git status.
	var exclude []string
	for _, action := range actions {
		exclude = append(exclude, action.exclude...)
	}
	if err := updateExclude(store, checkout, exclude); err != nil {
		return err
	}

	for _, action := range actions {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := apply(ctx, root, checkout, action); err != nil {
			return fmt.Errorf("%s: %w", action.Target, err)
		}
		if report != nil {
			report(action)
		}
	}
	return nil
}

func apply(ctx context.Context, root *os.Root, checkout git.Checkout, action Action) error {
	switch action.Verb {
	case Linked:
		if action.mark {
			if err := checkout.SkipWorktree(ctx, action.Target); err != nil {
				return err
			}
			if err := root.RemoveAll(action.Target); err != nil {
				return err
			}
		}
		if err := root.MkdirAll(filepath.Dir(action.Target), 0o755); err != nil {
			return err
		}
		// The folder is known to be inside the worktree by now. Root.Symlink
		// would do, but on Windows its links to absolute paths can't be opened.
		return os.Symlink(action.link, filepath.Join(root.Name(), action.Target))
	case Copied:
		for _, f := range action.files {
			if action.mark {
				if err := checkout.SkipWorktree(ctx, f.target); err != nil {
					return err
				}
			}
			if err := write(root, f); err != nil {
				return err
			}
		}
	}
	return nil
}

func write(root *os.Root, f file) error {
	if err := root.MkdirAll(filepath.Dir(f.target), 0o755); err != nil {
		return err
	}
	var from io.Reader = bytes.NewReader(f.content)
	if !f.render {
		source, err := os.Open(f.source)
		if err != nil {
			return err
		}
		defer source.Close()
		from = source
	}
	// Removing first copes with read-only files, and never writes through a link.
	if err := root.Remove(f.target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	to, err := root.OpenFile(f.target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Chmod(f.mode), to.Close())
}
