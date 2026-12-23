package rpc_test

import (
	"path/filepath"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// freshAPI is a service whose list at hand is older than what it can fetch.
type freshAPI struct{ *fake.Fake }

func (freshAPI) Rules() []model.Rule      { return []model.Rule{{Type: "Match", HitCount: 1}} }
func (freshAPI) FreshRules() []model.Rule { return []model.Rule{{Type: "Match", HitCount: 2}} }

// wrapAPI hides the service's optional methods, as split.Notices does.
type wrapAPI struct{ app.API }

func (w wrapAPI) Unwrap() app.API { return w.API }

// Clients that ask once (the command line, agents) get the rules fetched for
// them; the window, which hears of the newer list, gets the one at hand.
func TestRulesFetchedForOneShotClients(t *testing.T) {
	h := &harness{dir: shortDir(t), fake: fake.NewInstant()}
	srv, err := rpc.Start(h.dir, rpc.Options{API: wrapAPI{freshAPI{h.fake}}, Version: "test", AuditDir: filepath.Join(h.dir, "logs")})
	if err != nil {
		t.Skipf("local interface: %v", err)
	}
	t.Cleanup(func() { srv.Close() })
	for client, want := range map[string]int64{rpc.KindUI: 1, rpc.KindCtl: 2, rpc.KindMCP + ":claude": 2} {
		if r := h.dial(t, client, false).Rules(); len(r) != 1 || r[0].HitCount != want {
			t.Errorf("%s: rules = %+v, want %d hits", client, r, want)
		}
	}
}
