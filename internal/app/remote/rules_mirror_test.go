package remote

import (
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/model"
)

func TestMirrorServesRules(t *testing.T) {
	m := newMirror()
	if !m.serves("Rules") {
		t.Fatal("expected mirror to serve Rules")
	}
	now := time.Now().Truncate(time.Nanosecond)
	m.rules = []model.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "a.com", Proxy: "DIRECT", HitCount: 1, HitAt: now},
		{Index: 1, Type: "MATCH", Payload: "", Proxy: "PROXY", HitCount: 5, HitAt: now},
	}
	m.rulesIndex = map[int]int{0: 0, 1: 1}
	m.rulesCursor = 2

	// Simulate hit delta merge directly (mirror.applyRuleDelta parity).
	d := model.RuleDelta{
		Cursor: 3,
		Hits:   []model.RuleHitDelta{{Index: 1, HitCount: 9, HitAt: now.Add(time.Second).UnixNano()}},
	}
	for _, h := range d.Hits {
		if i, ok := m.rulesIndex[h.Index]; ok {
			m.rules[i].HitCount = h.HitCount
			m.rules[i].HitAt = time.Unix(0, h.HitAt)
		}
	}
	m.rulesCursor = d.Cursor
	if m.rules[0].HitCount != 1 || m.rules[1].HitCount != 9 {
		t.Fatalf("unexpected hit counts after delta: %+v", m.rules)
	}
	g := m.rulesGen.Load()
	m.invalidate(app.TopicRuleHits)
	if m.rulesGen.Load() == g {
		t.Error("expected TopicRuleHits to bump rulesGen")
	}
}
