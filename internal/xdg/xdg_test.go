package xdg

import (
	"path/filepath"
	"testing"
)

func TestDirs(t *testing.T) {
	home, elsewhere := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the same on Windows
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "relative/is/ignored")
	t.Setenv("XDG_CACHE_HOME", elsewhere)
	for _, tc := range []struct {
		f    func() (string, error)
		want string
	}{
		{Config, filepath.Join(home, ".config", "rig")},
		{State, filepath.Join(home, ".local", "state", "rig")},
		{Cache, filepath.Join(elsewhere, "rig")},
	} {
		if got, err := tc.f(); err != nil || got != tc.want {
			t.Errorf("got %q, %v; want %q", got, err, tc.want)
		}
	}
}
