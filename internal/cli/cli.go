// Package cli defines rig's commands. It is the only package that prints or
// chooses exit codes.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/alecthomas/kong"

	"github.com/ewilazarus/rig/internal/hook"
	"github.com/ewilazarus/rig/internal/state"
)

// Exit codes.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	exitLocked  = 75 // EX_TEMPFAIL: another rig is working on this worktree
)

const description = `Make any git worktree ready to work in, and clean up after it.

rig never creates or deletes worktrees.`

type app struct {
	ConfigDir string           `name:"config" short:"C" type:"path" placeholder:"DIR" help:"Use this config instead of the matched one."`
	Quiet     bool             `short:"q" help:"Only print errors."`
	Version   kong.VersionFlag `help:"Print the version."`

	Up     upCmd     `cmd:"" group:"lifecycle" help:"Apply links and copies, then run setup hooks (no-op if ready)."`
	Down   downCmd   `cmd:"" group:"lifecycle" help:"Run teardown hooks; leaves the worktree on disk."`
	Status statusCmd `cmd:"" group:"inspect" help:"Show one worktree's state, last error and changed fingerprints."`
	Ls     lsCmd     `cmd:"" group:"inspect" help:"List this repo's worktrees and their state."`
	Env    envCmd    `cmd:"" group:"inspect" help:"Print the RIG_* variables that hooks and templates see."`
	Init   initCmd   `cmd:"" group:"configure" help:"Create a config for this repo."`
	Edit   editCmd   `cmd:"" group:"configure" help:"Open this repo's config in $$EDITOR."`
	Doctor doctorCmd `cmd:"" group:"configure" help:"Check config and recorded state."`
	Cache  cacheCmd  `cmd:"" group:"hooks" help:"Get, set or check values that persist between runs."`
}

var groups = []kong.Group{
	{Key: "lifecycle", Title: "Lifecycle:"},
	{Key: "inspect", Title: "Inspect:"},
	{Key: "configure", Title: "Configure:"},
	{Key: "hooks", Title: "For use inside hooks:"},
}

// silentExit ends the program with a code but no error message.
type silentExit int

func (e silentExit) Error() string { return fmt.Sprintf("exit %d", int(e)) }

// earlyExit is how kong's help and version flags stop parsing.
type earlyExit int

// Run executes rig with args and returns its exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			exit, ok := r.(earlyExit)
			if !ok {
				panic(r)
			}
			code = int(exit)
		}
	}()

	if len(args) == 0 {
		args = []string{"--help"}
	}

	var a app
	parser, err := kong.New(&a,
		kong.Name("rig"),
		kong.Description(description),
		kong.Writers(stdout, stderr),
		kong.Exit(func(code int) { panic(earlyExit(code)) }),
		kong.Vars{"version": "rig " + version()},
		kong.ExplicitGroups(groups),
		kong.ConfigureHelp(kong.HelpOptions{Compact: true, FlagsLast: true, NoExpandSubcommands: true}),
	)
	if err != nil {
		fmt.Fprintf(stderr, "rig: %v\n", err)
		return exitFailure
	}

	parsed, err := parser.Parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "rig: %v\nRun \"rig --help\" for usage.\n", err)
		return exitUsage
	}

	s := &session{
		ctx:       ctx,
		configDir: a.ConfigDir,
		stdout:    stdout,
		ui:        newUI(stderr, a.Quiet),
		log:       newLogger(stderr),
	}
	return s.exitCode(parsed.Run(s))
}

// session carries what every command needs.
type session struct {
	ctx       context.Context // lives exactly as long as one command
	configDir string
	stdout    io.Writer
	ui        *ui
	log       *slog.Logger
}

func (s *session) exitCode(err error) int {
	if err == nil {
		return exitOK
	}
	if silent, ok := errors.AsType[silentExit](err); ok {
		return int(silent)
	}
	if errors.Is(err, context.Canceled) {
		s.ui.errorf("interrupted")
		return exitFailure
	}
	s.ui.errorf("%v", err)
	if failed, ok := errors.AsType[*hook.Error](err); ok {
		if failed.Tail != "" {
			fmt.Fprintf(s.ui.w, "\n%s\n\n", failed.Tail)
		}
		fmt.Fprintf(s.ui.w, "full output: %s\n", failed.LogPath)
	}
	if errors.Is(err, state.ErrLocked) {
		return exitLocked
	}
	return exitFailure
}

func newLogger(w io.Writer) *slog.Logger {
	var level slog.Level
	if err := level.UnmarshalText([]byte(os.Getenv("RIG_LOG"))); err != nil {
		return slog.New(slog.DiscardHandler)
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// buildVersion is set by the release workflow.
var buildVersion string

func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}
