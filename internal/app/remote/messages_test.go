package remote_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/rpc"
	"lanflow/internal/rpc/rpctest"
)

// The window reads and changes the messages over the local interface; what it
// read is dropped when a notice comes.
func TestMessagesOverTheWire(t *testing.T) {
	s := rpctest.Start(t, nil)
	c := dialWindow(t, s)
	c.OnChange(func(app.Topic) {})
	if m := c.Messages(); len(m.Pending)+len(m.Recent) != 0 {
		t.Fatalf("messages %+v", m)
	}
	n := app.NewNotice(app.EvSyncPending, "同步需要你确认", "说明")
	n.Raw = "https://example.com/secret"
	s.Fake.PushNotice(n)
	s.Fake.PushNotice(app.NewNotice(app.EvCoreUpdated, "内核已更新", ""))
	deadline := time.Now().Add(5 * time.Second)
	for len(c.Messages().Recent) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the window keeps the messages it read first")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m := c.Messages()
	if len(m.Pending) != 1 || m.Pending[0].Actions[0] != app.ActOpen || m.Pending[0].Raw != "example.com/***" || m.Pending[0].Label(app.ActOpen) == "" {
		t.Fatalf("messages %+v", m)
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(c.ReadMessages(m.Through))
	if c.Messages().UnreadRecent() {
		t.Error("still unread")
	}
	ok(c.IgnoreMessage(m.Pending[0].ID))
	ok(c.ClearMessages(m.Through))
	if m := c.Messages(); len(m.Pending)+len(m.Recent) != 0 {
		t.Errorf("messages %+v", m)
	}
	ok(c.RestoreMessages())
	ok(c.KeepMessage(app.Notice{Key: "action", Level: app.NoticeFailed, Title: "没能导出"}))
	if m := c.Messages(); len(m.Recent) != 2 || m.Recent[0].Title != "没能导出" {
		t.Errorf("messages %+v", m)
	}
}

// Reading the messages, at every one that comes, costs the window nothing else
// that it read.
func TestMessagesKeepOtherReads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rpctest sets up the pipe there, for its own API only")
	}
	dir, err := os.MkdirTemp("/tmp", "lf") // unix socket paths are limited to ~104 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s := &rpctest.Server{Dir: dir, Fake: fake.NewInstant()}
	api := &countCustomAPI{Fake: s.Fake}
	srv, err := rpc.Start(s.Dir, rpc.Options{API: api, Version: "test", AuditDir: filepath.Join(s.Dir, "logs")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	c := dialWindow(t, s)
	c.OnChange(func(app.Topic) {})
	time.Sleep(200 * time.Millisecond) // the events of the start
	c.CustomRules()
	reads := api.custom.Load()
	for name, do := range map[string]func() error{
		"ReadMessages":    func() error { return c.ReadMessages(1) },
		"IgnoreMessage":   func() error { return c.IgnoreMessage(1) },
		"ClearMessages":   func() error { return c.ClearMessages(1) },
		"RestoreMessages": c.RestoreMessages,
		"KeepMessage":     func() error { return c.KeepMessage(app.Notice{Key: "a", Title: "b"}) },
	} {
		if err := do(); err != nil {
			t.Fatal(err)
		}
		c.CustomRules()
		if n := api.custom.Load(); n != reads {
			t.Errorf("%s dropped the other reads", name)
			reads = n
		}
	}
}

// Agents neither read nor change the messages, and a window of this version
// does not stay on a service without them.
func TestMessagesForTheWindowOnly(t *testing.T) {
	for _, name := range []string{"Messages", "ReadMessages", "IgnoreMessage", "ClearMessages", "RestoreMessages", "KeepMessage"} {
		if m, ok := rpc.Lookup(name); !ok || m.Level != rpc.LevelUI {
			t.Errorf("%s: %+v", name, m)
		}
	}
	if rpc.ProtocolVersion < 7 {
		t.Errorf("protocol version %d (6 had no Messages)", rpc.ProtocolVersion)
	}
}
