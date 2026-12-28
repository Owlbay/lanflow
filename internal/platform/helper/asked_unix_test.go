//go:build (darwin && !ios) || (linux && !android)

package helper

import (
	"context"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/platform/perm"
)

// What is called off is killed until the user has agreed, and waited for from
// then on: it has an outcome that is not that it was called off.
func TestRunAsked(t *testing.T) {
	oldRuns, oldPoll := commandRuns, agreedPoll
	t.Cleanup(func() { commandRuns, agreedPoll = oldRuns, oldPoll })
	agreedPoll = 10 * time.Millisecond
	for _, tc := range []struct {
		name, script string
		agrees       bool
		killed, ok   bool
		out          string
	}{
		{"before the yes", "exec sleep 20", false, true, false, ""},
		{"after the yes", "sleep 0.5; echo done", true, false, true, "done"},
		{"after the yes, fails", "sleep 0.5; echo no; exit 3", true, false, false, "no"},
		// The command has the output of a prompt that was killed.
		{"left behind", "sleep 5 & exec sleep 20", false, true, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandRuns = func(pid int, since time.Time) bool {
				return pid > 0 && time.Since(since) < time.Minute && tc.agrees
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var agreed atomic.Int32
			time.AfterFunc(200*time.Millisecond, cancel)
			start := time.Now()
			out, err := runAsked(perm.OnAgreed(ctx, func() { agreed.Add(1) }), "/bin/sh", "-c", tc.script)
			if (err == nil) != tc.ok || killed(ctx, err) != tc.killed || strings.TrimSpace(string(out)) != tc.out {
				t.Errorf("out %q, err %v, killed %v", out, err, killed(ctx, err))
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("took %v", d)
			}
			if (agreed.Load() == 1) != tc.agrees {
				t.Errorf("told of a yes %d times", agreed.Load())
			}
		})
	}
	if _, err := runAsked(context.Background(), "lanflow-no-such-program"); err == nil || killed(context.Background(), err) {
		t.Errorf("err = %v", err)
	} else if _, ok := err.(*exec.Error); !ok {
		t.Errorf("err = %T", err)
	}
}
