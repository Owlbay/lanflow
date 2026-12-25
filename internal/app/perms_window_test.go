package app_test

import (
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
	"lanflow/internal/rpc/rpctest"
)

// The window's process goes away under a prompt: what else it asked for does
// not come.
func TestWindowProcessGone(t *testing.T) {
	svc, f, shown, answer := app.ServiceWithPrompts(t)
	srv := rpctest.StartAPI(t, nil, func(*fake.Fake) app.API { return svc })
	c, err := srv.Dial("ui", false)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = c.RequestPermissions([]app.Permission{perm.Keychain, perm.Helper}) }()
	<-shown
	_ = c.Close()
	waiting := func() bool {
		for _, p := range svc.Permissions() {
			if p.Waiting {
				return true
			}
		}
		return false
	}
	for end := time.Now().Add(10 * time.Second); waiting(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("still waiting: %+v", svc.Permissions())
		}
	}
	// The next prompt is that of a click since, and the only other one.
	done := make(chan error, 1)
	go func() { done <- svc.Authorize(app.FromTray(), perm.VPN, app.Work{}) }()
	if id := <-shown; id != perm.VPN {
		t.Fatalf("a prompt for %s", id)
	}
	answer <- perm.Allowed
	if err := <-done; err != nil || len(f.Requests()) != 2 {
		t.Fatalf("err = %v, prompts %v", err, f.Requests())
	}
}
