package app

import (
	"context"
	"testing"

	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
)

// ServiceWithPrompts is a service that lacks every permission, with prompts
// the test answers, for the tests that reach it through the local interface.
func ServiceWithPrompts(t *testing.T) (s *Service, f *perm.Fake, shown <-chan Permission, answer chan<- perm.State) {
	h, f := permHarness(t, perm.NotAsked)
	p := holdPrompts(f)
	return h.s, f, p.shown, p.answer
}

// ServiceWithHelper is a service without TUN's helper, whose installation
// tells shown and ends as the test answers. installs counts them.
func ServiceWithHelper(t *testing.T) (s *Service, shown <-chan struct{}, answer chan<- error, installs func() int) {
	h := newHarness(t, nil)
	p := &promptedHelper{fakeHelper: h.helper, shown: make(chan struct{}, 9), answer: make(chan error)}
	h.s.d.helper = p
	return h.s, p.shown, p.answer, func() int {
		h.helper.mu.Lock()
		defer h.helper.mu.Unlock()
		return len(h.helper.installs)
	}
}

type promptedHelper struct {
	*fakeHelper
	shown  chan struct{}
	answer chan error
}

func (p *promptedHelper) Install(ctx context.Context, o helper.InstallOptions) error {
	p.shown <- struct{}{}
	select {
	case err := <-p.answer:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	return p.fakeHelper.Install(ctx, o)
}

// nothingPrompts reports whether the last prompt is gone, with what was done
// about it. Shutdown does not wait for that.
func (s *Service) nothingPrompts() bool {
	s.perms.mu.Lock()
	defer s.perms.mu.Unlock()
	return s.perms.open == nil
}
