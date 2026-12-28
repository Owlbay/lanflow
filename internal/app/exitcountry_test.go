package app

import (
	"context"
	"testing"

	"lanflow/internal/model"
)

// TestExitCountry: Proxies() tells where a node was measured to exit, from an
// earlier run too, and nothing for one of which only the name says it; pages
// hear of it once, not at every probe that finds the same.
func TestExitCountry(t *testing.T) {
	h := newHarness(t, nil)
	startCore(t, h)
	const node, other = "东京 03", "香港 01"
	country := func(n string) string {
		p, ok := h.s.Proxies().Proxies[n]
		if !ok {
			t.Fatalf("no node %s", n)
		}
		return p.ExitCountry
	}
	set := func(info model.ExitInfo) bool {
		h.s.mu.Lock()
		defer h.s.mu.Unlock()
		return h.s.setExitLocked(info)
	}
	h.s.mu.Lock()
	clear(h.s.state.exits)
	h.s.mu.Unlock()

	set(model.ExitInfo{Node: node, Source: model.LocateName, Place: &model.Place{Country: "JP"}})
	if got := country(node); got != "" {
		t.Errorf("only its name says %q", got)
	}
	if err := h.s.probeNode(context.Background(), node); err != nil {
		t.Fatal(err)
	}
	if got := country(node); got != "HK" { // what fakeLoc measures
		t.Errorf("measured in HK, told %q", got)
	}
	measured := model.ExitInfo{Node: node, Source: model.LocateProbe, Place: &model.Place{Country: "HK"}}
	if set(measured) {
		t.Error("the same country again counts as another")
	}
	measured.Place = &model.Place{Country: "US"}
	if !set(measured) {
		t.Error("another country does not count as one")
	}

	h.loc.mu.Lock()
	h.loc.countries = map[string]string{node: "SG", other: "KR", "没有这个节点": "FR"}
	h.loc.mu.Unlock()
	if a, b := country(node), country(other); a != "US" || b != "KR" {
		t.Errorf("told %q and %q, want what the exit map has, then what is kept", a, b)
	}
	if _, ok := h.s.Proxies().Proxies["没有这个节点"]; ok {
		t.Error("a node that is gone is back")
	}
}
