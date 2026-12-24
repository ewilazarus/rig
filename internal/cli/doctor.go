package cli

import (
	"github.com/ewilazarus/rig/internal/doctor"
)

type doctorCmd struct {
	Path string `arg:"" optional:"" default:"." type:"path" help:"A path in the repo. Defaults to the current folder."`
	Fix  bool   `help:"Repair what can be repaired without deleting your files."`
	JSON bool   `name:"json" help:"Print JSON."`
}

func (c *doctorCmd) Run(s *session) error {
	checkout, dir, err := s.locate(c.Path)
	if err != nil {
		return err
	}
	rig, err := s.rig(false)
	if err != nil {
		return err
	}
	findings, err := doctor.Check(s.ctx, doctor.Options{Rig: rig, Checkout: checkout, ConfigDir: dir})
	if err != nil {
		return err
	}

	failed, fixable := false, 0
	for i := range findings {
		f := &findings[i]
		if c.Fix && f.Fixable {
			if err := f.Fix(); err != nil {
				return err
			}
		}
		failed = failed || f.Level == doctor.Error && !f.Fixed
		if f.Fixable && !f.Fixed {
			fixable++
		}
	}
	if c.JSON {
		if findings == nil {
			findings = []doctor.Finding{}
		}
		if err := s.printJSON(findings); err != nil {
			return err
		}
	} else {
		for _, f := range findings {
			label := string(f.Level)
			if f.Fixed {
				label = "fixed"
			}
			if f.Level == doctor.Error && !f.Fixed {
				s.ui.errorf("%s", f.Message) // shown even with --quiet
				continue
			}
			s.ui.step(label, f.Message, 0)
		}
		if fixable > 0 {
			s.ui.printf("%d of these can be repaired with rig doctor --fix\n", fixable)
		}
		if len(findings) == 0 {
			s.ui.done("healthy")
		}
	}
	if failed {
		return silentExit(exitFailure)
	}
	return nil
}
