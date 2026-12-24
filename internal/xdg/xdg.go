// Package xdg returns rig's base directories. It follows the XDG defaults on
// macOS too, where os.UserConfigDir would return ~/Library.
package xdg

import (
	"os"
	"path/filepath"
)

// Config returns the folder holding one config directory per repo.
func Config() (string, error) { return dir("XDG_CONFIG_HOME", ".config") }

// State returns the folder holding records, locks and logs.
func State() (string, error) { return dir("XDG_STATE_HOME", ".local", "state") }

// Cache returns the folder holding one cache per repo.
func Cache() (string, error) { return dir("XDG_CACHE_HOME", ".cache") }

func dir(env string, fallback ...string) (string, error) {
	// The XDG specification says to ignore relative paths.
	if base := os.Getenv(env); filepath.IsAbs(base) {
		return filepath.Join(base, "rig"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append(append([]string{home}, fallback...), "rig")...), nil
}
