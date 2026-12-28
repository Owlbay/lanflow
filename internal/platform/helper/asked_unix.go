//go:build (darwin && !ios) || (linux && !android)

package helper

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"lanflow/internal/platform/perm"
)

// agreedPoll is how often a prompt is looked at for the user's yes.
var agreedPoll = 500 * time.Millisecond

// runAsked runs name, which has the user agree to a command and then runs it
// as root, and returns its combined output. When ctx ends before they agreed,
// name is killed, and its prompt goes with it. After that it is waited for:
// the command would go on without it.
func runAsked(ctx context.Context, name string, args ...string) ([]byte, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = w, w
	since, poll, runs := time.Now(), agreedPoll, commandRuns
	cmd.Cancel = func() error {
		if runs(cmd.Process.Pid, since) {
			return os.ErrProcessDone // nothing to end: Wait has how it ends
		}
		err := cmd.Process.Kill()
		if errors.Is(err, os.ErrPermission) { // it has become root meanwhile
			return os.ErrProcessDone
		}
		return err
	}
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	out := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(r)
		_ = r.Close()
		out <- b
	}()
	over := make(chan struct{})
	go func() {
		tick := time.NewTicker(poll)
		defer tick.Stop()
		for {
			select {
			case <-over:
				return
			case <-tick.C:
				if runs(cmd.Process.Pid, since) {
					perm.Agreed(ctx)
					return
				}
			}
		}
	}()
	err = cmd.Wait()
	close(over)
	if killed(ctx, err) {
		return nil, err // the command may have the pipe still
	}
	return <-out, err
}

// killed reports whether err, of runAsked, is that ctx ended before the user
// was seen to agree, rather than how the command ended.
func killed(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() == nil {
		return false
	}
	var exit *exec.ExitError
	return !errors.As(err, &exit) || !exit.Exited()
}
