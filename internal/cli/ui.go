package cli

import (
	"fmt"
	"io"
	"os"
	"time"
)

// ui writes progress and errors for people to stderr.
type ui struct {
	w     io.Writer
	quiet bool
	color bool
	dirty bool // an unfinished line is on screen
}

func newUI(w io.Writer, quiet bool) *ui {
	return &ui{w: w, quiet: quiet, color: isTerminal(w) && os.Getenv("NO_COLOR") == ""}
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

const (
	red   = "31"
	green = "32"
	dim   = "2"
)

func (u *ui) paint(code, s string) string {
	if !u.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (u *ui) printf(format string, args ...any) {
	if !u.quiet {
		fmt.Fprintf(u.w, format, args...)
	}
}

// step reports one completed action, such as a link or a hook.
func (u *ui) step(verb, detail string, took time.Duration) {
	u.clear()
	line := fmt.Sprintf("  %-8s %s", verb, detail)
	if took > 0 {
		line = fmt.Sprintf("%-48s %s", line, u.paint(dim, fmt.Sprintf("%.1fs", took.Seconds())))
	}
	u.printf("%s\n", line)
}

// working shows a hook that has started. On a terminal, the next line of
// progress replaces it.
func (u *ui) working(verb, detail string) {
	if u.color && !u.quiet {
		fmt.Fprintf(u.w, "  %-8s %s", verb, u.paint(dim, detail+" ..."))
		u.dirty = true
	}
}

func (u *ui) clear() {
	if u.dirty {
		fmt.Fprint(u.w, "\r\x1b[K")
		u.dirty = false
	}
}

func (u *ui) done(format string, args ...any) {
	u.printf("%s\n", u.paint(green, fmt.Sprintf(format, args...)))
}

func (u *ui) errorf(format string, args ...any) {
	u.clear()
	fmt.Fprintf(u.w, "%s %s\n", u.paint(red, "rig:"), fmt.Sprintf(format, args...))
}
