package cli

import "errors"

type doctorCmd struct{}

func (doctorCmd) Run(*session) error { return errors.New("not implemented yet") }
