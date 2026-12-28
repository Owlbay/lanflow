//go:build darwin && !ios

package perm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

func TestNotificationsState(t *testing.T) {
	for status, want := range map[int]State{
		unNotDetermined: NotAsked, unDenied: Blocked, unAuthorized: Allowed, unProvisional: Allowed, 9: Unknown,
	} {
		if got := notificationsState(status); got != want {
			t.Errorf("%d: %s, want %s", status, got, want)
		}
	}
}

// TestNotificationsOutsideApp: the notification center ends a process that is
// not an app's, such as this test, when it asks for it.
func TestNotificationsOutsideApp(t *testing.T) {
	for exe, want := range map[string]bool{
		"/Applications/Lanflow.app/Contents/MacOS/Lanflow":    true,
		"/private/tmp/go-build1/b001/perm.test":               false,
		"/Users/a/Lanflow.app.old/lanflow":                    false,
		"/Applications/Lanflow.app/Contents/Resources/mihomo": false,
	} {
		if got := inBundle(exe); got != want {
			t.Errorf("%s: %v", exe, got)
		}
	}
	if notificationCenter(func(objc.ID) { t.Error("there is a notification center") }) {
		t.Error("a test has notifications")
	}
	ctx := context.Background()
	if st := (notifications{}).Query(ctx); st != Unsupported {
		t.Errorf("query: %s", st)
	}
	if st, err := (notifications{}).Request(ctx); st != Unsupported || err != nil {
		t.Errorf("request: %s, %v", st, err)
	}
}

func TestNotificationsError(t *testing.T) {
	str := func(s string) objc.ID { return class("NSString").Send(sel("stringWithUTF8String:"), s) }
	nsError := func(domain string, code int) objc.ID {
		return class("NSError").Send(sel("errorWithDomain:code:userInfo:"), str(domain), code, objc.ID(0))
	}
	if err := notificationsError(0); err != nil {
		t.Errorf("no error: %v", err)
	}
	if err := notificationsError(nsError("UNErrorDomain", unNotAllowed)); err != errNotAllowed {
		t.Errorf("not allowed: %v", err)
	}
	for _, e := range []objc.ID{nsError("UNErrorDomain", 100), nsError("Other", unNotAllowed)} {
		if err := notificationsError(e); err == nil || err == errNotAllowed || err.Error() == "" {
			t.Errorf("another error: %v", err)
		}
	}
}

// TestAwaitNotifications: the answer may come from the prompt or from the
// system settings; no answer is none, and an error is not a refusal unless
// macOS showed no prompt.
func TestAwaitNotifications(t *testing.T) {
	boom := errors.New("boom")
	is := func(st State) func(context.Context) State { return func(context.Context) State { return st } }
	said := func(err error) chan error { c := make(chan error, 1); c <- err; return c }
	const never = time.Hour
	for _, c := range []struct {
		name         string
		answered     chan error
		query        func(context.Context) State
		poll, giveUp time.Duration
		want         State
		err          error
	}{
		{"allowed", said(nil), is(Allowed), never, never, Allowed, nil},
		{"refused", said(nil), is(Blocked), never, never, Blocked, nil},
		{"refused, with an error", said(errNotAllowed), is(Blocked), never, never, Blocked, nil},
		{"no prompt", said(errNotAllowed), is(NotAsked), never, never, Blocked, nil},
		{"failed", said(boom), is(NotAsked), never, never, NotAsked, boom},
		{"allowed in the settings", make(chan error), is(Allowed), time.Millisecond, never, Allowed, nil},
		{"left alone", make(chan error), is(NotAsked), never, time.Millisecond, NotAsked, nil},
	} {
		if st, err := awaitNotifications(context.Background(), c.answered, c.query, c.poll, c.giveUp); st != c.want || err != c.err {
			t.Errorf("%s: %s, %v; want %s, %v", c.name, st, err, c.want, c.err)
		}
	}
	// The user called it off: the prompt is still there, and its answer counts.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	answered := make(chan error)
	go func() { time.Sleep(20 * time.Millisecond); answered <- nil }()
	st, err := awaitNotifications(ctx, answered, func(ctx context.Context) State {
		if ctx.Err() != nil {
			t.Error("looked with a ctx that is over")
		}
		return Allowed
	}, never, never)
	if st != Allowed || err != nil {
		t.Errorf("a late answer: %s, %v", st, err)
	}
}

// TestNotificationsSettings: macOS 13 has another name for the page.
func TestNotificationsSettings(t *testing.T) {
	if a, b := notificationsSettings(12), notificationsSettings(13); a == b {
		t.Errorf("both %s", a)
	}
}
