package fake

import (
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/model"
)

// The runtime rules of the fake look like the core's, not like the config:
// a page that compares them with the custom rules by text shows it here.
func TestRuntimeRulesAsTheCoreReports(t *testing.T) {
	f := NewInstant()
	total := len(f.Rules())
	r, err := f.SaveCustomRule(model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "Example.COM", Target: "DIRECT"})
	if err != nil {
		t.Fatal(err)
	}
	rules := f.Rules()
	if len(rules) != total+1 {
		t.Fatalf("%d rules after adding one to %d", len(rules), total)
	}
	if x := rules[0]; x.Type != "DomainSuffix" || x.Payload != "example.com" || !x.Custom || x.CustomID != r.ID {
		t.Fatalf("custom rule = %+v", x)
	}
	if x := rules[len(rules)-1]; x.Type != "Match" || x.Custom || x.CustomID != "" {
		t.Fatalf("last rule = %+v", x)
	}
	m, err := f.TestRule("www.example.com")
	if err != nil || m.CustomID != r.ID || m.RuleIndex != 0 || !m.Custom {
		t.Fatalf("TestRule = %+v, %v", m, err)
	}
	if err := f.DeleteCustomRule(r.ID); err != nil || len(f.Rules()) != total {
		t.Fatalf("after the delete: %d rules, %v", len(f.Rules()), err)
	}

	if err := f.StartCore(); err != nil {
		t.Fatal(err)
	}
	var got []app.Topic
	defer f.OnChange(func(tp app.Topic) { got = append(got, tp) })()
	hits := func() (n int64) {
		for _, x := range f.Rules() {
			n += x.HitCount
		}
		return n
	}
	before := hits()
	for range 20 {
		f.RefreshRules()
	}
	if n := hits() - before; n != 20 || len(got) != 20 || got[0] != app.TopicRuleHits {
		t.Fatalf("%d hits, events %v", n, got)
	}
}
