package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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

// route_domain finds the rule for the domain in whatever spelling it was
// saved, and replaces one that never matched even when the target is right.
func TestRouteDomainSpelling(t *testing.T) {
	srv := rpctest.Start(t, func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil })
	s := newSession(t, srv)
	s.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "claude-code"}})
	old, err := srv.Fake.SaveCustomRule(model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "*.dead.ai", Target: "香港 01"})
	if err != nil {
		t.Fatal(err)
	}
	n := len(srv.Fake.CustomRules())
	route := func(args map[string]any) (res RouteResult) {
		t.Helper()
		args["target"] = "香港 01"
		text, isErr := s.tool("route_domain", args)
		if isErr {
			t.Fatal(text)
		}
		if err := json.Unmarshal([]byte(text), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := route(map[string]any{"domain": "*.Dead.ai"})
	if !res.Applied || res.Rule.ID != old.ID || res.Rule.Payload != "dead.ai" || !strings.Contains(strings.Join(res.Notes, "\n"), "never matched") {
		t.Fatalf("dead rule: %+v", res)
	}
	if res = route(map[string]any{"domain": "DEAD.ai."}); res.Applied || res.Rule.ID != old.ID {
		t.Fatalf("the same rule again: %+v", res)
	}
	if res = route(map[string]any{"domain": "例子.中国", "dry_run": true}); res.Diff[0] != "+ DOMAIN-SUFFIX,xn--fsqu00a.xn--fiqs8s,香港 01" {
		t.Fatalf("dry run: %q", res.Diff)
	}
	if got := len(srv.Fake.CustomRules()); got != n {
		t.Fatalf("%d custom rules, want %d", got, n)
	}
	text, isErr := s.tool("route_domain", map[string]any{"domain": "*.dead.ai", "target": "DIRECT", "rule_type": "DOMAIN"})
	if !isErr || !strings.Contains(text, "dead.ai") {
		t.Fatalf("a wildcard in a full domain: %s", text)
	}
}
