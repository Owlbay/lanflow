package app_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
	"lanflow/internal/syncfile"
)

// wrapped hides the service's methods outside app.API, as split.Notices does.
type wrapped struct{ app.API }

func (w wrapped) Unwrap() app.API { return w.API }

// dialService serves s on the local interface and connects as `lanflow ctl`
// at a terminal, whose writes can be undone.
func dialService(t *testing.T, s *app.Service) *remote.Client {
	t.Helper()
	base := "/tmp" // a unix socket path is limited to 104 bytes
	if runtime.GOOS == "windows" {
		base = ""
	}
	dir, err := os.MkdirTemp(base, "lf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if runtime.GOOS == "windows" {
		t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-test-`+filepath.Base(dir))
	}
	srv, err := rpc.Start(dir, rpc.Options{API: wrapped{s}, Version: "test", AuditDir: filepath.Join(dir, "logs"),
		Prompt: func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	c, err := remote.Dial(rpc.WithInteractive(context.Background()), remote.Options{DataDir: dir, Client: rpc.KindCtl, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	c.Timeout = 10 * time.Second
	t.Cleanup(func() { c.Close() })
	return c
}

// Undo brings back the very rules there were, also the spellings that saving
// a rule rewrites or refuses now (specs/rule-hit-count, decision 4).
func TestUndoRestoresRulesVerbatim(t *testing.T) {
	old := []model.CustomRule{
		{ID: "r-a", Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"},
		{ID: "r-full", Type: "DOMAIN", Payload: "*.google.com", Target: "DIRECT"},
		{ID: "r-b", Type: "DOMAIN", Payload: "b.example", Target: "DIRECT"},
		{ID: "r-suffix", Type: "DOMAIN-SUFFIX", Payload: "*.google.com", Target: "DIRECT"},
		{ID: "r-c", Type: "DOMAIN", Payload: "c.example", Target: "DIRECT"},
	}
	save := func(id, typ string) func(*testing.T, *remote.Client) error {
		return func(_ *testing.T, c *remote.Client) error {
			_, err := c.SaveCustomRule(model.CustomRule{ID: id, Type: typ, Payload: "google.com", Target: "REJECT"})
			return err
		}
	}
	for _, tc := range []struct {
		name  string
		write func(*testing.T, *remote.Client) error
	}{
		{"delete DOMAIN", func(_ *testing.T, c *remote.Client) error { return c.DeleteCustomRule("r-full") }},
		{"delete DOMAIN-SUFFIX", func(_ *testing.T, c *remote.Client) error { return c.DeleteCustomRule("r-suffix") }},
		{"change DOMAIN", save("r-full", "DOMAIN")},
		{"change DOMAIN-SUFFIX", save("r-suffix", "DOMAIN-SUFFIX")},
		{"add", save("", "DOMAIN-SUFFIX")},
		{"move", func(_ *testing.T, c *remote.Client) error { return c.MoveCustomRule("r-full", 2) }},
		{"apply a file without them", func(t *testing.T, c *remote.Client) error {
			path := filepath.Join(t.TempDir(), "lanflow.yaml")
			data := syncfile.Encode(syncfile.Doc{Settings: c.Settings(),
				CustomRules: []syncfile.Rule{{Type: "DOMAIN", Payload: "file.example", Target: "DIRECT"}}})
			if err := os.WriteFile(path, data, 0o600); err != nil {
				return err
			}
			_, err := c.ApplyConfigFile(path, false)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := app.NewServiceWithRules(t, old)
			c := dialService(t, s)
			if err := tc.write(t, c); err != nil {
				t.Fatal(err)
			}
			if slices.Equal(s.CustomRules(), old) {
				t.Fatal("the write changed nothing")
			}
			var u rpc.UndoResult
			if err := c.Conn().CallAPI(context.Background(), "Undo", nil, &u); err != nil {
				t.Errorf("undo: %v", err)
			}
			if got := s.CustomRules(); !slices.Equal(got, old) {
				t.Errorf("after undo:\n%+v\nwant:\n%+v", got, old)
			}
		})
	}
}

// Undoing a write to the proxy chains restores the rules as well: when they
// are the same nothing is loaded for them.
func TestUndoOfChainsLeavesRulesAlone(t *testing.T) {
	old := []model.CustomRule{{ID: "r-full", Type: "DOMAIN", Payload: "*.google.com", Target: "DIRECT"}}
	s, reloads := app.NewServiceWithRules(t, old)
	c := dialService(t, s)
	if _, err := c.SetProxyChains([]model.ProxyChain{{Name: "中转", Hops: []string{"DIRECT", "REJECT"}}}); err != nil {
		t.Fatal(err)
	}
	before := reloads()
	if err := c.Conn().CallAPI(context.Background(), "Undo", nil, nil); err != nil {
		t.Fatal(err)
	}
	if n := reloads() - before; n > 1 { // the chains' own
		t.Errorf("%d reloads", n)
	}
	if got := s.CustomRules(); !slices.Equal(got, old) || len(s.ProxyChains()) != 0 {
		t.Errorf("rules %+v, chains %+v", got, s.ProxyChains())
	}
}

// Restoring rules unchecked is for undo only: no client can call it.
func TestRestoreCustomRulesIsNoMethod(t *testing.T) {
	s, _ := app.NewServiceWithRules(t, nil)
	c := dialService(t, s)
	if err := c.Conn().CallAPI(context.Background(), "RestoreCustomRules", []any{[]model.CustomRule{}}, nil); err == nil {
		t.Fatal("RestoreCustomRules can be called")
	}
}

// Undo brings an authentication back that cannot be read while the service still
// has it, sealed or opened since, and otherwise keeps the one that took its place, with a word.
// The proxy is open at no time.
func TestUndoOfUnreadableAuthentication(t *testing.T) {
	type patch = map[string]any
	auth := func(l ...string) patch { return patch{"Advanced": patch{"authentication": l}} }
	const allow = "allow" // the user allows the keychain
	for name, steps := range map[string][]any{
		"another option":                     {patch{"TrayMode": true}},
		"authentication":                     {auth("n:pw")},
		"authentication and LAN":             {patch{"AllowLAN": true, "Advanced": patch{"authentication": []string{"n:pw"}}}},
		"authentication, another option":     {auth("n:pw"), patch{"TrayMode": true}},
		"twice":                              {auth("n:pw"), auth("m:pw")},
		"cleared after that":                 {auth("n:pw"), auth()},
		"cleared, another option in between": {auth("n:pw"), patch{"TrayMode": true}, auth()},
		"allowed after another option":       {patch{"TrayMode": true}, allow},
		"allowed after it":                   {auth("n:pw"), allow},
		"twice, then allowed":                {auth("n:pw"), auth("m:pw"), allow},
		"twice, allowed in between":          {auth("n:pw"), allow, auth("m:pw")},
		"allowed before it":                  {patch{"TrayMode": true}, allow, auth("n:pw")},
	} {
		for _, reason := range []string{model.UnreadableWaiting, model.UnreadableMissing, model.UnreadableChanged} {
			t.Run(name+", "+reason, func(t *testing.T) {
				s := app.NewServiceWithLockedAuth(t, reason)
				c := dialService(t, s.Service)
				before, allowed, entered := s.Settings(), false, false
				writes, desc := 0, ""
				for _, step := range steps {
					if step == allow {
						if reason == model.UnreadableWaiting {
							if err := s.Allow(); err != nil {
								t.Fatal(err)
							}
							allowed = true
						}
						continue
					}
					var res rpc.PatchResult
					if err := c.Conn().CallAPI(context.Background(), "PatchSettings", []any{step, false}, &res); err != nil {
						t.Fatal(err)
					}
					entered = entered || step.(patch)["Advanced"] != nil
					if res.Applied {
						writes++
					}
				}
				for range writes {
					var u rpc.UndoResult
					if err := c.Conn().CallAPI(context.Background(), "Undo", nil, &u); err != nil {
						t.Fatal(err)
					}
					desc += u.Desc
					if len(s.ForCore()) == 0 {
						t.Fatalf("the proxy is open after %q", u.Desc)
					}
				}
				now := s.Settings()
				if now.TrayMode != before.TrayMode || now.AllowLAN != before.AllowLAN {
					t.Error("the other options are not back")
				}
				lost := reason == model.UnreadableChanged && entered
				if strings.Contains(desc, "没有恢复") != lost || lost != slices.Equal(now.Advanced.Authentication, []string{"n:pw"}) {
					t.Errorf("lost %v: %q, %q", lost, desc, now.Advanced.Authentication)
				}
				if s.Status().AuthLocked == (lost || allowed) {
					t.Errorf("AuthLocked = %v", s.Status().AuthLocked)
				}
				if reason == model.UnreadableWaiting && !lost { // their own again
					if err := s.Allow(); err != nil {
						t.Fatal(err)
					}
					if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{app.LockedCred}) {
						t.Errorf("with the keychain allowed: %q", got)
					}
				}
			})
		}
	}
}

// Nor is what undo restores an authentication with.
func TestRestoreSettingsIsNoMethod(t *testing.T) {
	s, _ := app.NewServiceWithRules(t, nil)
	c := dialService(t, s)
	if err := c.Conn().CallAPI(context.Background(), "RestoreSettings", []any{s.Settings(), s.Settings()}, nil); err == nil {
		t.Fatal("RestoreSettings can be called")
	}
}
