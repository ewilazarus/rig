package cli

import "errors"

var errStub = errors.New("not implemented yet")

type (
	upCmd     struct{}
	downCmd   struct{}
	statusCmd struct{}
	lsCmd     struct{}
	envCmd    struct{}
	initCmd   struct{}
	editCmd   struct{}
	doctorCmd struct{}
	cacheCmd  struct{}
)

func (upCmd) Run(*session) error     { return errStub }
func (downCmd) Run(*session) error   { return errStub }
func (statusCmd) Run(*session) error { return errStub }
func (lsCmd) Run(*session) error     { return errStub }
func (envCmd) Run(*session) error    { return errStub }
func (initCmd) Run(*session) error   { return errStub }
func (editCmd) Run(*session) error   { return errStub }
func (doctorCmd) Run(*session) error { return errStub }
func (cacheCmd) Run(*session) error  { return errStub }
