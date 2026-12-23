package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
	"lanflow/internal/rpc/rpctest"
)

func TestFindDomainRule(t *testing.T) {
	cur := []model.CustomRule{
		{ID: "dead", Type: "DOMAIN-SUFFIX", Payload: "*.example.ai", Target: "DIRECT"},
		{ID: "full", Type: "DOMAIN", Payload: "example.ai", Target: "DIRECT"},
		{ID: "live", Type: "DOMAIN-SUFFIX", Payload: "Example.AI", Target: "DIRECT"},
		{ID: "dot", Type: "DOMAIN", Payload: "例子.中国", Target: "DIRECT"},
		{ID: "bad", Type: "DOMAIN", Payload: "*.other.ai", Target: "DIRECT"},
	}
	for _, c := range []struct {
		typ, payload string
		at           int
		live         bool
	}{
		{"DOMAIN-SUFFIX", "example.ai", 2, true},
		{"DOMAIN", "example.ai", 1, true},
		{"DOMAIN", "xn--fsqu00a.xn--fiqs8s", 3, false},
		{"DOMAIN", "other.ai", -1, false},
		{"DOMAIN-KEYWORD", "example.ai", -1, false},
	} {
		if at, live := findDomainRule(cur, model.CustomRule{Type: c.typ, Payload: c.payload}); at != c.at || live != c.live {
			t.Errorf("%s,%s = %d %v, want %d %v", c.typ, c.payload, at, live, c.at, c.live)
		}
	}
	if at, live := findDomainRule(cur[:1], model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "example.ai"}); at != 0 || live {
		t.Errorf("only a dead rule = %d %v", at, live)
	}
}

// routeSession is a session whose writes the user always allows, and
// route_domain on it with target 香港 01 unless args name another.
func routeSession(t *testing.T) (*rpctest.Server, *session, func(args map[string]any) RouteResult) {
	t.Helper()
	srv := rpctest.Start(t, func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil })
	s := newSession(t, srv)
	s.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "claude-code"}})
	return srv, s, func(args map[string]any) (res RouteResult) {
		t.Helper()
		if args["target"] == nil {
			args["target"] = "香港 01"
		}
		text, isErr := s.tool("route_domain", args)
		if isErr {
			t.Fatal(text)
		}
		if err := json.Unmarshal([]byte(text), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
}

func saveRules(t *testing.T, srv *rpctest.Server, rules ...model.CustomRule) []model.CustomRule {
	t.Helper()
	for _, r := range srv.Fake.CustomRules() {
		if err := srv.Fake.DeleteCustomRule(r.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range slices.Backward(rules) { // each is placed first
		if _, err := srv.Fake.SaveCustomRule(r); err != nil {
			t.Fatal(err)
		}
	}
	return srv.Fake.CustomRules()
}

// A rule for the domain that never matched as it was saved is left alone,
// also when its target is right: the new rule goes first, before the rules
// that would take the domain in the old one's place, in a single write.
func TestRouteDomainDeadRule(t *testing.T) {
	srv, s, route := routeSession(t)
	old := saveRules(t, srv,
		model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "ai", Target: "DIRECT"},
		model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "*.dead.ai", Target: "香港 01"})
	diff := []string{"+ DOMAIN-SUFFIX,dead.ai,香港 01", "  DOMAIN-SUFFIX,ai,DIRECT", "  DOMAIN-SUFFIX,*.dead.ai,香港 01"}
	checkNotes := func(res RouteResult) {
		t.Helper()
		if n := strings.Join(res.Notes, "\n"); !strings.Contains(n, "*.dead.ai") || !strings.Contains(n, "never matches") || !strings.Contains(n, "can be deleted") || !strings.Contains(n, old[1].ID) {
			t.Errorf("notes: %q", res.Notes)
		}
	}

	res := route(map[string]any{"domain": "*.Dead.ai", "dry_run": true})
	if res.Applied || !slices.Equal(res.Diff, diff) {
		t.Errorf("dry run: %+v", res)
	}
	checkNotes(res)
	if got := srv.Fake.CustomRules(); !slices.Equal(got, old) {
		t.Fatalf("the dry run changed the rules: %+v", got)
	}

	res = route(map[string]any{"domain": "*.Dead.ai"})
	if !res.Applied || !res.Verified || res.Rule.ID == old[1].ID || !slices.Equal(res.Diff, diff) {
		t.Errorf("applied: %+v", res)
	}
	checkNotes(res)
	got := srv.Fake.CustomRules()
	if len(got) != 3 || got[0] != res.Rule || got[0].Payload != "dead.ai" || !slices.Equal(got[1:], old) {
		t.Fatalf("rules: %+v", got)
	}

	// The new rule is found from now on, in any spelling.
	if again := route(map[string]any{"domain": "DEAD.ai."}); again.Applied || !again.Verified || again.Rule.ID != res.Rule.ID {
		t.Errorf("the same rule again: %+v", again)
	}
	// One undo takes back all of it.
	if text, isErr := s.tool("undo", nil); isErr {
		t.Fatal(text)
	}
	if got := srv.Fake.CustomRules(); !slices.Equal(got, old) {
		t.Errorf("after undo: %+v", got)
	}
}

// A rule in effect is updated where it is, and the diff shows it there.
func TestRouteDomainUpdatesInPlace(t *testing.T) {
	srv, _, route := routeSession(t)
	old := saveRules(t, srv,
		model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "first.ai", Target: "DIRECT"},
		model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "Live.AI", Target: "DIRECT"},
		model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "last.ai", Target: "DIRECT"})
	diff := []string{"  DOMAIN-SUFFIX,first.ai,DIRECT", "- DOMAIN-SUFFIX,Live.AI,DIRECT", "+ DOMAIN-SUFFIX,live.ai,香港 01", "  DOMAIN-SUFFIX,last.ai,DIRECT"}
	if res := route(map[string]any{"domain": "live.ai", "dry_run": true}); !slices.Equal(res.Diff, diff) {
		t.Errorf("dry run: %q", res.Diff)
	}
	res := route(map[string]any{"domain": "live.ai"})
	if !res.Applied || !res.Verified || res.Rule.ID != old[1].ID || !slices.Equal(res.Diff, diff) {
		t.Errorf("applied: %+v", res)
	}
	want := []model.CustomRule{old[0], {ID: old[1].ID, Type: "DOMAIN-SUFFIX", Payload: "live.ai", Target: "香港 01"}, old[2]}
	if got := srv.Fake.CustomRules(); !slices.Equal(got, want) {
		t.Errorf("rules: %+v", got)
	}
}

func TestRouteDomainPunycode(t *testing.T) {
	_, _, route := routeSession(t)
	if res := route(map[string]any{"domain": "例子.中国", "dry_run": true}); res.Diff[0] != "+ DOMAIN-SUFFIX,xn--fsqu00a.xn--fiqs8s,香港 01" {
		t.Fatalf("dry run: %q", res.Diff)
	}
}

// What `lanflow mcp` refuses itself is said in the language set in Lanflow,
// also after the user changed it during the session.
func TestRouteDomainErrorLanguage(t *testing.T) {
	was := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(was) })
	srv, s, _ := routeSession(t)
	for _, c := range []struct{ lang, want string }{
		{i18n.EN, "wildcard"}, {i18n.ZH, "完整域名不支持通配符"}, {i18n.EN, "wildcard"},
	} {
		set := srv.Fake.Settings()
		set.Language = c.lang
		if err := srv.Fake.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		// The fake shares this process and set its language; the service
		// is another process than `lanflow mcp`.
		i18n.SetLang(i18n.ZH)
		if c.lang == i18n.ZH {
			i18n.SetLang(i18n.EN)
		}
		text, isErr := s.tool("route_domain", map[string]any{"domain": "*.dead.ai", "target": "DIRECT", "rule_type": "DOMAIN"})
		if !isErr || !strings.Contains(text, c.want) || !strings.Contains(text, "dead.ai") {
			t.Errorf("%s: %s", c.lang, text)
		}
	}
}

// When the settings cannot be read the language stays as it is.
func TestServiceLanguageUnread(t *testing.T) {
	was := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(was) })
	srv := rpctest.Start(t, nil)
	c, err := srv.Dial("mcp:test", false)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		useServiceLanguage(context.Background(), c)
		if got := i18n.Lang(); got != lang {
			t.Errorf("%s became %s", lang, got)
		}
	}
}
