// Command rig makes any git worktree ready to work in, and cleans up after it.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ewilazarus/rig/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
