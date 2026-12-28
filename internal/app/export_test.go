package app

import (
	"io"
	"net/http"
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

// LockedCred is what that authentication is.
const LockedCred = lockedCred

// LockedAuth is a service with an authentication that cannot be read, for reason.
type LockedAuth struct {
	*Service
	Allow   func() error    // the user allows the keychain
	ForCore func() []string // the authentication the core is given
}

func NewServiceWithLockedAuth(t *testing.T, reason string) LockedAuth {
	t.Helper()
	l := newLockedData(t, nil)
	ks := newLockedKeychain(nil)
	switch reason {
	case model.UnreadableWaiting:
		ks = l.allowing()
	case model.UnreadableChanged:
		must(t, second(newLocalVaultKey(ks.Set)))
	}
	s, _ := l.openWithSecrets(ks)
	if u := s.Unreadable(); u.Reason != reason || !u.Auth {
		t.Fatalf("Unreadable = %+v", u)
	}
	return LockedAuth{s, func() error { return allowKeychain(s) }, func() []string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.lockedAuth.effective(s.state.settings.Advanced.Authentication)
	}}
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// NewServiceWithAgent is a service on test doubles that decrypts with the
// capture agent whose control API is at ctl (host:port); poll reads the
// agent's records as the service does every capturePoll.
func NewServiceWithAgent(t *testing.T, ctl string) (s *Service, poll func()) {
	t.Helper()
	h := newHarness(t, nil)
	r := &captureRun{ctl: ctl, stdin: nopWriteCloser{io.Discard}, done: make(chan struct{}), http: &http.Client{}}
	close(r.done)
	h.s.capst.mu.Lock()
	h.s.capst.run, h.s.capst.enabled = r, true
	h.s.capst.mu.Unlock()
	return h.s, func() { h.s.capturePoll(r) }
}

// LastCaptureID is the record ID after which the next agent goes on.
func LastCaptureID(s *Service) int64 {
	s.capst.mu.Lock()
	defer s.capst.mu.Unlock()
	return s.capst.lastID
}
