package split

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// ruleOptions are the service's rule operations outside app.API that
// internal/rpc looks for: current hit counts for a client that reads once,
// and undo that puts the rules and the settings back as they were.
type ruleOptions interface {
	FreshRules() []model.Rule
	RestoreCustomRules([]model.CustomRule) error
	RestoreSettings(base, next model.Settings) (bool, error)
}

var _ ruleOptions = (*app.Service)(nil)

// optionsAPI is a service with them.
type optionsAPI struct {
	*fake.Fake
	restored [][]model.CustomRule
	auths    []string // of the settings restored
}

func (a *optionsAPI) RestoreSettings(base, next model.Settings) (bool, error) {
	a.auths = append(a.auths, base.Advanced.Authentication...)
	return false, a.UpdateSettings(base, next)
}

func (*optionsAPI) FreshRules() []model.Rule {
	return []model.Rule{{Type: "Match", Proxy: "fresh", HitCount: 7}}
}

func (a *optionsAPI) RestoreCustomRules(r []model.CustomRule) error {
	a.restored = append(a.restored, r)
	return nil
}

// The service process serves its API inside NewNotices (main_split.go). The
// interface server must still find these operations: without them `lanflow
// ctl` and MCP silently read old hit counts, and undo rewrites the rules.
func TestNoticesPassRuleOptions(t *testing.T) {
	svc := &optionsAPI{Fake: fake.NewInstant()}
	box := NewNotices(svc)
	if box.Unwrap() != app.API(svc) {
		t.Error("Unwrap is not the service")
	}

	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp" // unix socket paths are short
	}
	dir, err := os.MkdirTemp(base, "lfs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if runtime.GOOS == "windows" {
		t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-split-test-`+filepath.Base(dir))
	} else {
		t.Setenv("LANFLOW_SOCKET", filepath.Join(dir, "s.sock"))
	}
	srv, err := rpc.Start(dir, rpc.Options{API: box, Version: "test", AuditDir: filepath.Join(dir, "logs")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	c, err := remote.Dial(rpc.WithInteractive(context.Background()), remote.Options{DataDir: dir, Client: rpc.KindCtl, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.Timeout = 10 * time.Second

	if r := c.Rules(); len(r) != 1 || r[0].Proxy != "fresh" || r[0].HitCount != 7 {
		t.Errorf("a client that reads once got %d rules, not the fresh ones", len(r))
	}
	old := svc.CustomRules()
	if _, err := c.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Conn().CallAPI(context.Background(), "Undo", nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(svc.restored) != 1 || !slices.Equal(svc.restored[0], old) {
		t.Errorf("undo restored %+v, want once %+v", svc.restored, old)
	}

	svc.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Auth: true}, 0)
	patch := map[string]any{"Advanced": map[string]any{"authentication": []string{"n:pw"}}}
	if err := c.Conn().CallAPI(context.Background(), "PatchSettings", []any{patch, false}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Conn().CallAPI(context.Background(), "Undo", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(svc.auths, []string{"n:pw"}) {
		t.Errorf("undo restored the settings over %q", svc.auths)
	}
}
