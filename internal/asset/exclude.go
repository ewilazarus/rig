package asset

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ewilazarus/rig/internal/git"
	"github.com/ewilazarus/rig/internal/state"
)

const (
	excludeBegin = "# >>> rig >>>"
	excludeEnd   = "# <<< rig <<<"
)

var (
	excludeBlock  = regexp.MustCompile(`(?ms)^` + excludeBegin + `$.*?^` + excludeEnd + `$\n?`)
	excludeEscape = regexp.MustCompile(`[\\*?\[ ]`)
)

// updateExclude rewrites rig's block in the exclude file, which all of the
// repo's worktrees share. Everything outside the block is left as it is.
func updateExclude(store *state.Store, checkout git.Checkout, targets []string) error {
	unlock, err := store.LockWait(fmt.Sprintf("repo-%x", sha256.Sum256([]byte(checkout.CommonDir)))[:21])
	if err != nil {
		return err
	}
	defer unlock()

	path := filepath.Join(checkout.CommonDir, "info", "exclude")
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	after := excludeBlock.ReplaceAllString(string(before), "")
	if len(targets) > 0 {
		if after != "" && !strings.HasSuffix(after, "\n") {
			after += "\n"
		}
		after += excludeBegin + "\n"
		for _, target := range targets {
			after += "/" + excludeEscape.ReplaceAllString(target, `\$0`) + "\n"
		}
		after += excludeEnd + "\n"
	}
	if after == string(before) {
		return nil
	}
	return state.WriteFile(path, []byte(after), mode)
}
