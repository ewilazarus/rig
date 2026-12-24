// Package hook decides which hooks run, what they see, and runs them.
package hook

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ewilazarus/rig/internal/config"
)

// Names of variables that commands other than Env care about.
const (
	EventVar          = "RIG_EVENT"
	GoneVar           = "RIG_GONE"
	CacheNamespaceVar = "RIG_CACHE_NAMESPACE"
)

// Inputs is what the RIG_* variables are made from.
type Inputs struct {
	ID           string
	Branch       string // empty on a detached HEAD
	Worktree     string
	RepoDir      string
	CacheDir     string
	Config       *config.Config
	Vars         map[string]string // override Config.Vars
	Fingerprints map[string]string
}

var notAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Env returns the variables that hooks and templates see.
func Env(in Inputs) map[string]string {
	safeBranch := func(sep string) string {
		return strings.Trim(notAlnum.ReplaceAllString(strings.ToLower(in.Branch), sep), sep)
	}
	env := map[string]string{
		"RIG_ID":           in.ID,
		"RIG_BRANCH":       in.Branch,
		"RIG_BRANCH_SLUG":  safeBranch("-"),
		"RIG_BRANCH_SNAKE": safeBranch("_"),
		"RIG_WORKTREE":     in.Worktree,
		"RIG_REPO":         filepath.Base(in.Config.Dir),
		"RIG_REPO_DIR":     in.RepoDir,
		"RIG_CONFIG_DIR":   in.Config.Dir,
		"RIG_ASSETS_DIR":   in.Config.AssetsDir(),
		"RIG_BIN_DIR":      in.Config.BinDir(),
		"RIG_CACHE_DIR":    in.CacheDir,
	}
	for _, vars := range []map[string]string{in.Config.Vars, in.Vars} {
		for name, value := range vars {
			env[config.VarPrefix+config.EnvName(name)] = value
		}
	}
	for name, value := range in.Fingerprints {
		env[config.FingerprintPrefix+config.EnvName(name)] = value
	}
	return env
}

// Fingerprints hashes each named set of files under root. A file that can't be
// read counts as missing, which differs from any content.
func Fingerprints(root string, defs []config.Fingerprint) map[string]string {
	prints := make(map[string]string, len(defs))
	for _, def := range defs {
		h := sha256.New()
		// Lengths keep "a"+"bc" apart from "ab"+"c".
		add := func(b []byte) {
			h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(b))))
			h.Write(b)
		}
		for _, name := range slices.Sorted(slices.Values(def.Files)) {
			add([]byte(name))
			content, err := os.ReadFile(filepath.Join(root, name))
			if err != nil {
				h.Write([]byte{0})
				continue
			}
			h.Write([]byte{1})
			add(content)
		}
		prints[def.Name] = hex.EncodeToString(h.Sum(nil))[:12]
	}
	return prints
}

// Select returns the commands of every group whose conditions hold for branch.
func Select(groups []config.HookGroup, branch string) []string {
	var commands []string
	for _, group := range groups {
		if !holds(group.Conditions, branch) {
			continue
		}
		for _, command := range group.Commands {
			if strings.TrimSpace(command) != "" {
				commands = append(commands, command)
			}
		}
	}
	return commands
}

func holds(c config.Conditions, branch string) bool {
	if c.IfBranchMatches != "" && (branch == "" || !config.Match(c.IfBranchMatches, branch)) {
		return false
	}
	return c.IfBranchNotMatches == "" || branch == "" || !config.Match(c.IfBranchNotMatches, branch)
}

// Sorted returns env as sorted NAME=value pairs.
func Sorted(env map[string]string) []string {
	pairs := make([]string, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		pairs = append(pairs, name+"="+env[name])
	}
	return pairs
}
