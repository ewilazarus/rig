//go:build unix

package hook

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestRunnerDoesNotWaitForBackgroundProcesses(t *testing.T) {
	r := newRunner(t)
	r.Stream = &bytes.Buffer{}
	start := time.Now()
	if err := r.Run(context.Background(), "setup", []string{"sleep 20 & echo $! > pid"}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("waited %v", took)
	}
	pid, _ := strconv.Atoi(output(t, r, "pid"))
	if !alive(pid) {
		t.Error("a background process must outlive its hook")
	}
	syscall.Kill(pid, syscall.SIGKILL)
}

func TestCancelStopsGrandchildren(t *testing.T) {
	r := newRunner(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for i := 0; i < 500; i++ {
			if b, _ := os.ReadFile(filepath.Join(r.Dir, "pid")); len(b) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	err := r.Run(ctx, "setup", []string{`sh -c 'trap "" TERM; echo $$ > pid; while :; do sleep 1; done' & wait`})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	pid, convErr := strconv.Atoi(output(t, r, "pid"))
	if convErr != nil {
		t.Fatal(convErr)
	}
	for i := 0; alive(pid); i++ {
		if i > 300 {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("grandchild survived")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }
