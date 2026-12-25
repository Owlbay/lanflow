package rpc_test

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/rpc"
)

type testWindowHost struct{}

func (testWindowHost) Split() bool                      { return true }
func (testWindowHost) ShowWindow(string)                {}
func (testWindowHost) SetBackground(bool)               {}
func (testWindowHost) Quit()                            {}
func (testWindowHost) SetShortcut(string, string) error { return nil }

func TestSendUIResult(t *testing.T) {
	dir := shortDir(t)
	if runtime.GOOS == "windows" {
		t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-test-`+filepath.Base(dir))
	}
	srv, err := rpc.Start(dir, rpc.Options{
		API:      fake.NewInstant(),
		Version:  "test",
		AuditDir: filepath.Join(dir, "logs"),
		Host:     testWindowHost{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	if srv.SendUI(rpc.UIAskQuit, "") {
		t.Fatal("SendUI without an attached window should return false")
	}

	got := make(chan rpc.UICommand, 1)
	c, err := remote.Dial(rpc.WithInteractive(context.Background()), remote.Options{
		DataDir: dir,
		Client:  "ui",
		Version: "test",
		OnUI:    func(u rpc.UICommand) { got <- u },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	res, err := c.AttachUI(nil, "")
	if err != nil || res.Forwarded {
		t.Fatalf("AttachUI = %+v, %v", res, err)
	}
	if !srv.SendUI(rpc.UIAskQuit, "now") {
		t.Fatal("SendUI with an attached window should return true")
	}
	select {
	case u := <-got:
		if u.Cmd != rpc.UIAskQuit || u.Arg != "now" {
			t.Fatalf("got UI command %+v", u)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for UI command")
	}

	_ = c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for srv.UIAttached() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.SendUI(rpc.UIAskQuit, "") {
		t.Fatal("SendUI after the UI session closed should return false")
	}
}

type trayWindowHost struct {
	testWindowHost
	dark, known bool
}

func (h trayWindowHost) TrayDark() (dark, known bool) { return h.dark, h.known }

// The window asks the service, which has the tray, how dark the menu bar is.
func TestTrayDark(t *testing.T) {
	for _, tc := range []struct {
		host        rpc.Host
		dark, known bool
	}{
		{trayWindowHost{dark: true, known: true}, true, true},
		{trayWindowHost{known: true}, false, true},
		{trayWindowHost{}, false, false},
		{testWindowHost{}, false, false}, // without a tray
	} {
		dir := shortDir(t)
		if runtime.GOOS == "windows" {
			t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-test-`+filepath.Base(dir))
		}
		srv, err := rpc.Start(dir, rpc.Options{API: fake.NewInstant(), Version: "test", AuditDir: filepath.Join(dir, "logs"), Host: tc.host})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = srv.Close() })
		c, err := remote.Dial(context.Background(), remote.Options{DataDir: dir, Client: "ui", Version: "test"})
		if err != nil {
			t.Fatal(err)
		}
		if dark, known := c.TrayDark(); dark != tc.dark || known != tc.known {
			t.Errorf("%+v: TrayDark = %v, %v", tc.host, dark, known)
		}
		_ = c.Close()
		if _, known := c.TrayDark(); known {
			t.Error("known without a connection")
		}
	}
}

// frontHost notes what it is told of the window's place.
type frontHost struct {
	testWindowHost
	front    chan bool
	attached chan struct{}
	gone     chan struct{}
}

func (h frontHost) SetFront(front bool) { h.front <- front }
func (h frontHost) WindowAttached()     { h.attached <- struct{}{} }
func (h frontHost) WindowGone()         { h.gone <- struct{}{} }

// The service knows whether the window is in front: the last the window said,
// and that it is not once it is gone. Only the window that is attached counts.
func TestFrontReported(t *testing.T) {
	dir := shortDir(t)
	if runtime.GOOS == "windows" {
		t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-test-`+filepath.Base(dir))
	}
	host := frontHost{front: make(chan bool, 64), attached: make(chan struct{}, 8), gone: make(chan struct{}, 8)}
	srv, err := rpc.Start(dir, rpc.Options{API: fake.NewInstant(), Version: "test", AuditDir: filepath.Join(dir, "logs"), Host: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	dial := func() *remote.Client {
		t.Helper()
		c, err := remote.Dial(rpc.WithInteractive(context.Background()), remote.Options{DataDir: dir, Client: "ui", Version: "test"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	hears := func(c <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatalf("not told that the window %s", what)
		}
	}

	win, other := dial(), dial()
	other.SetFront(true) // is no window
	select {
	case got := <-host.front:
		t.Fatalf("told %v by a client that is not the window", got)
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := win.AttachUI(nil, ""); err != nil {
		t.Fatal(err)
	}
	hears(host.attached, "attached")
	if len(host.front) != 0 || len(host.gone) != 0 {
		t.Errorf("as it attached: front told %d times, gone %d times", len(host.front), len(host.gone))
	}
	for i := range 40 { // the last one wins, whatever is dropped on the way
		win.SetFront(i%2 == 0)
	}
	win.SetFront(true)
	time.Sleep(200 * time.Millisecond)
	last := false
	for len(host.front) > 0 {
		last = <-host.front
	}
	if !last {
		t.Error("the last value was lost")
	}
	// It leaves, once however often it says so, comes back, and leaves again.
	for range 2 {
		if err := win.DetachUI(); err != nil {
			t.Fatal(err)
		}
	}
	hears(host.gone, "left")
	if _, err := win.AttachUI(nil, ""); err != nil {
		t.Fatal(err)
	}
	hears(host.attached, "came back")
	if err := win.DetachUI(); err != nil {
		t.Fatal(err)
	}
	hears(host.gone, "left again")
	if _, err := win.AttachUI(nil, ""); err != nil {
		t.Fatal(err)
	}
	hears(host.attached, "came back again")
	_ = win.Close()
	hears(host.gone, "ended")
	if len(host.gone) != 0 {
		t.Error("told twice")
	}
}
