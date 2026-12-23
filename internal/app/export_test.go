package app

import (
	"testing"

	"lanflow/internal/model"
)

// NewServiceWithRules is a service on test doubles with a running core and
// these rules stored as an earlier version saved them, for the tests of
// package app_test, which may import what imports app. reloads counts the
// configs the core was given since.
func NewServiceWithRules(t *testing.T, rules []model.CustomRule) (s *Service, reloads func() int) {
	t.Helper()
	h, rc := newRuleHarness(t)
	if _, err := h.s.d.store.SetCustomRules(rules); err != nil {
		t.Fatal(err)
	}
	h.s.refreshStore(TopicRules)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	n := 0
	rc.set(func() { rc.onReload = func() { rc.set(func() { n++ }) } })
	return h.s, func() int {
		rc.mu.Lock()
		defer rc.mu.Unlock()
		return n
	}
}
