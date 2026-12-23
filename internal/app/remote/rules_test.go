package remote_test

import (
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
	"lanflow/internal/rpc/rpctest"
)

type countCustomAPI struct {
	*fake.Fake
	custom atomic.Int32
}

func (a *countCustomAPI) CustomRules() []model.CustomRule {
	a.custom.Add(1)
	return a.Fake.CustomRules()
}

// The window keeps the rules it read, so asking for the hits again has to
// reach the service, and the event that follows has to drop the kept list:
// a page opened again would otherwise show the old hits for good.
func TestRefreshRulesThroughReadCache(t *testing.T) {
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
	if err := c.StartCore(); err != nil {
		t.Fatal(err)
	}

	hits := func(rs []model.Rule) (n int64) {
		for _, r := range rs {
			n += r.HitCount
		}
		return n
	}
	// Events of the start may still be on their way: settle first.
	time.Sleep(200 * time.Millisecond)
	c.CustomRules()
	reads := api.custom.Load()
	for range 3 {
		before := hits(c.Rules())
		waitEvent(t, c, c.RefreshRules, app.TopicRuleHits)
		got := c.Rules()
		if hits(got) != before+1 {
			t.Fatalf("hits after a refresh = %d, want %d", hits(got), before+1)
		}
	}
	c.CustomRules()
	if n := api.custom.Load(); n != reads {
		t.Fatalf("asking for the hits dropped the other reads: %d calls, want %d", n, reads)
	}
}
