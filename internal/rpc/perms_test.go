package rpc_test

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
	"lanflow/internal/rpc"
	"lanflow/internal/rpc/rpctest"
)

// lacking is a service whose core cannot start for lack of a permission.
type lacking struct {
	*fake.Fake
	err error

	mu      sync.Mutex
	skipped []app.AuthError
	windows chan context.Context
}

func (l *lacking) StartCore() error { return l.err }

func (l *lacking) InstallTUNHelper() error { return l.err }

func (l *lacking) SetTUN(bool) error { return l.err }

func (l *lacking) SkippedForAgent(e *app.AuthError) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.skipped = append(l.skipped, *e)
}

func (l *lacking) RequestPermissionsFrom(window context.Context, ids []app.Permission) error {
	return l.from(window, func() error { return l.RequestPermissions(ids) })
}

func (l *lacking) RunPermissionOpFrom(window context.Context, op app.PermissionOp) error {
	return l.from(window, func() error { return l.RunPermissionOp(op) })
}

func (l *lacking) SwitchCoreFrom(window context.Context, version string) error {
	return l.from(window, func() error { return l.SwitchCore(version) })
}

// from waits for window to go when the test watches it.
func (l *lacking) from(window context.Context, do func() error) error {
	if l.windows == nil {
		return do()
	}
	l.windows <- window
	<-window.Done()
	return app.ErrAuthCanceled
}

// wrapped is l behind the messages of the service process (split.Notices).
type wrapped struct{ app.API }

func (w wrapped) Unwrap() app.API { return w.API }

// The window learns which permission a method lacks, and whether the system
// asks again. For an agent it is left to the user, whom nothing asks.
func TestAuthErrorCrossesProcesses(t *testing.T) {
	for _, want := range []app.AuthError{
		{Permission: perm.VPN, State: perm.NotAsked},
		{Permission: perm.VPN, State: perm.Blocked},
		{Permission: perm.Keychain, State: perm.Denied},
		{Permission: perm.Helper, State: perm.Allowed, Op: perm.RegisterCore},
	} {
		st := want.State
		l := &lacking{err: &want}
		s := rpctest.StartAPI(t, nil, func(f *fake.Fake) app.API { l.Fake = f; return wrapped{l} })
		dial := func(client string) app.API {
			c, err := s.Dial(client, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })
			return c
		}
		check := func(who string, api app.API) {
			for name, err := range map[string]error{"StartCore": api.StartCore(), "SetTUN": api.SetTUN(false)} {
				e, ok := app.AuthNeeded(err)
				if !ok || !errors.Is(err, app.ErrAuthNeeded) || *e != want || e.CanAsk() != (st != perm.Blocked) || err.Error() != l.err.Error() {
					t.Fatalf("%s, %s, %s: %#v", name, who, st, err)
				}
			}
		}
		ui := dial("ui")
		check("ui", ui)
		if len(l.skipped) != 0 {
			t.Fatalf("%s: the user's own click was left for later: %v", st, l.skipped)
		}
		ctl := dial("ctl")
		check("ctl", ctl)
		if len(l.skipped) != 2 || l.skipped[0] != want || l.skipped[1] != want {
			t.Fatalf("%s: skipped %v", st, l.skipped)
		}
		for _, id := range perm.All {
			if ctl.RequestPermissions([]app.Permission{id}) == nil || ctl.OpenPermissionSettings(id) == nil {
				t.Fatalf("an agent had the system ask for %s", id)
			}
		}
		for _, op := range perm.Ops {
			if ctl.RunPermissionOp(op) == nil {
				t.Fatalf("an agent had the system ask for %s", op)
			}
		}
		if ctl.SwitchCore("") == nil {
			t.Fatal("an agent had the system ask for a core")
		}
		if ps := l.Permissions(); len(ps) != 0 {
			t.Fatalf("asked for: %+v", ps)
		}
		if err := ui.RequestPermissions([]app.Permission{perm.VPN}); err != nil {
			t.Fatal(err)
		}
		if ps := ui.Permissions(); len(ps) != 1 || ps[0].State != perm.Allowed {
			t.Fatalf("status %+v", ps)
		}
	}
}

// Cancelling is told from failing in the window's process.
func TestAuthCanceledCrossesProcesses(t *testing.T) {
	l := &lacking{err: helper.ErrCanceled}
	s := rpctest.StartAPI(t, nil, func(f *fake.Fake) app.API { l.Fake = f; return l })
	c, err := s.Dial("ui", false)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.InstallTUNHelper(); !errors.Is(err, app.ErrAuthCanceled) || !errors.Is(err, helper.ErrCanceled) || errors.Is(err, app.ErrAuthNeeded) {
		t.Fatalf("err = %v", err)
	}
}

// What makes the system prompt ends with the window that called: when it says
// that it closes, and when its connection is gone. Another window's does not.
func TestPromptsEndWithWindow(t *testing.T) {
	for name, end := range map[string]func(c *remote.Client) error{
		"detached":   func(c *remote.Client) error { return c.DetachUI() },
		"connection": func(c *remote.Client) error { return c.Close() },
	} {
		for method, call := range map[string]func(c *remote.Client) error{
			"permissions": func(c *remote.Client) error { return c.RequestPermissions([]app.Permission{perm.Helper}) },
			"operation":   func(c *remote.Client) error { return c.RunPermissionOp(perm.RemoveHelper) },
			"core":        func(c *remote.Client) error { return c.SwitchCore("") },
		} {
			t.Run(name+"/"+method, func(t *testing.T) {
				h := &harness{dir: shortDir(t), fake: fake.NewInstant()}
				if runtime.GOOS == "windows" {
					t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-test-`+filepath.Base(h.dir))
				}
				l := &lacking{Fake: h.fake, windows: make(chan context.Context)}
				srv, err := rpc.Start(h.dir, rpc.Options{API: wrapped{l}, Version: "test", AuditDir: filepath.Join(h.dir, "logs"), Host: testWindowHost{}})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { srv.Close() })
				c, other := h.dial(t, "ui", false), h.dial(t, "ui", false)
				errs := make(chan error, 1)
				go func() { errs <- call(c) }()
				window := <-l.windows
				go func() { _ = call(other) }()
				stays := <-l.windows
				if window.Err() != nil {
					t.Fatal("ended before the window was closed")
				}
				if err := end(c); err != nil {
					t.Fatal(err)
				}
				select {
				case <-window.Done():
				case <-time.After(10 * time.Second):
					t.Fatal("goes on without the window")
				}
				if err := <-errs; err == nil || name == "detached" && !errors.Is(err, app.ErrAuthCanceled) {
					t.Fatalf("err = %v", err)
				}
				if stays.Err() != nil {
					t.Fatal("ended with the window of another")
				}
			})
		}
	}
}
