package cli

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ewilazarus/rig/internal/config"
	"github.com/ewilazarus/rig/internal/platform"
)

type editCmd struct {
	Path string `arg:"" optional:"" default:"." type:"path" help:"A path in the repo. Defaults to the current folder."`
}

func (c *editCmd) Run(s *session) error {
	_, dir, err := s.locate(c.Path)
	if err != nil {
		return err
	}
	editor := cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi")
	sh, err := platform.Sh()
	if err != nil {
		return err
	}
	// Like git, let the shell split an editor such as "code --wait".
	cmd := exec.CommandContext(s.ctx, sh, "-c", editor+` "$@"`, editor, filepath.Join(dir, config.FileName))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, s.stdout, s.ui.w
	return cmd.Run()
}
