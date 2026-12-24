package xdg

import "testing"

func TestDirs(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "relative/is/ignored")
	t.Setenv("XDG_CACHE_HOME", "/elsewhere")
	for _, tc := range []struct {
		f    func() (string, error)
		want string
	}{
		{Config, "/home/me/.config/rig"},
		{State, "/home/me/.local/state/rig"},
		{Cache, "/elsewhere/rig"},
	} {
		if got, err := tc.f(); err != nil || got != tc.want {
			t.Errorf("got %q, %v; want %q", got, err, tc.want)
		}
	}
}
