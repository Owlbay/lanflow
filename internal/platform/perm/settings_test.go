package perm

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func TestInstallState(t *testing.T) {
	for _, c := range []struct {
		may  bool
		err  error
		want State
	}{{true, nil, Allowed}, {false, nil, Blocked}, {false, errors.New("x"), Unknown}} {
		if got := installState(c.may, c.err); got != c.want {
			t.Errorf("installState(%v, %v) = %s, want %s", c.may, c.err, got, c.want)
		}
	}
}

// What has no prompt is never asked for one: Request only looks.
func TestSettingsItemHasNoPrompt(t *testing.T) {
	opened := 0
	it := settingsItem{query: func(context.Context) State { return Blocked },
		open: func(context.Context) error { opened++; return nil }}
	st, err := it.Request(context.Background())
	if st != Blocked || err != nil || opened != 0 {
		t.Fatalf("Request = %s, %v, opened %d", st, err, opened)
	}
}

// The local network is registered on Apple's systems alone: the service tells
// by it whether a failure to reach it may be the system's doing.
func TestLocalNetworkByPlatform(t *testing.T) {
	has := System()[LocalNetwork] != nil
	if want := wantsLocalNetwork(); has != want {
		t.Fatalf("local network registered: %v on %s", has, runtime.GOOS)
	}
}
