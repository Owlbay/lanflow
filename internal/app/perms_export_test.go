package app

import (
	"testing"

	"lanflow/internal/platform/perm"
)

// ServiceWithPrompts is a service that lacks every permission, with prompts
// the test answers, for the tests that reach it through the local interface.
func ServiceWithPrompts(t *testing.T) (s *Service, f *perm.Fake, shown <-chan Permission, answer chan<- perm.State) {
	h, f := permHarness(t, perm.NotAsked)
	p := holdPrompts(f)
	return h.s, f, p.shown, p.answer
}
