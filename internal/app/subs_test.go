package app

import (
	"errors"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// An update whose new content fails validation keeps the stored content,
// raises the §6.3 dialog notice and returns ErrInvalidConfig.
func TestUpdateInvalidConfigRaisesDialogNotice(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	_ = h.s.TakeNotices()
	cur, _ := h.store.Current()
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
	h.core.validateErr = errors.New("proxy 'xx' not found")
	err := h.s.UpdateSubscription(cur.ID)
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
	ns := h.s.TakeNotices()
	if len(ns) != 1 || ns[0].Kind != "invalid-config" || ns[0].Subject != cur.ID {
		t.Fatalf("notices = %+v", ns)
	}
	if data, _ := h.store.Content(cur.ID); string(data) != "proxies: []\n" {
		t.Fatalf("stored content replaced: %q", data)
	}
	if got, _ := h.store.Get(cur.ID); got.LastError == "" {
		t.Fatal("LastError not recorded")
	}

	// A good update afterwards clears the error without a notice.
	h.core.validateErr = nil
	if err := h.s.UpdateSubscription(cur.ID); err != nil {
		t.Fatal(err)
	}
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("unexpected notices %+v", ns)
	}
	if got, _ := h.store.Get(cur.ID); got.LastError != "" {
		t.Fatalf("LastError = %q", got.LastError)
	}
}

// A subscription imported without switching is validated too and dropped
// when it fails; the import phase is cleared afterwards.
func TestImportWithoutSwitchingValidates(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B"}
	h.core.validateErr = errors.New("bad")
	if _, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, false); err == nil {
		t.Fatal("invalid config must be rejected")
	}
	if n := len(h.store.List()); n != 1 {
		t.Fatalf("failed import kept: %d subscriptions", n)
	}
	if ph := h.s.Status().ImportPhase; ph != "" {
		t.Fatalf("ImportPhase = %q after import", ph)
	}
	h.core.validateErr = nil
	sub, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Current || sub.Name != "机场 B" || len(h.store.List()) != 2 {
		t.Fatalf("sub = %+v, %d subscriptions", sub, len(h.store.List()))
	}
	// Content that is not a Clash config fails before anything is stored.
	h.prof.fetched = profile.Fetched{Data: []byte("<html>")}
	if _, err := h.s.ImportSubscriptionURL("https://example.com/c", "", "", false, false); err == nil || len(h.store.List()) != 2 {
		t.Fatalf("err = %v, %d subscriptions", err, len(h.store.List()))
	}
}

// The first import starts the core. When only that start fails, the
// subscription is in and in use: the import succeeds, and the status says why
// the core is down. An error here would have the user import it again.
func TestFirstImportKeptWhenCoreFailsToStart(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		for _, s := range h.store.List() {
			_ = h.store.Delete(s.ID)
		}
	})
	setStartErr(h, errors.New("boom"))
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 A"}
	sub, err := h.s.ImportSubscriptionURL("https://example.com/a", "", "", false, true)
	if err != nil {
		t.Fatalf("import failed for the core's error: %v", err)
	}
	cur, ok := h.store.Current()
	if !ok || cur.ID != sub.ID || len(h.store.List()) != 1 {
		t.Fatalf("sub %+v, current %+v (%v), %d subscriptions", sub, cur, ok, len(h.store.List()))
	}
	if st := h.s.Status(); st.Core != model.CoreError || !strings.Contains(st.CoreError, "boom") {
		t.Fatalf("status %v %q", st.Core, st.CoreError)
	}
}

// An import that asks to switch is dropped when its config is invalid, as one
// that does not is: a failed import leaves nothing behind to import twice.
func TestImportSwitchingDropsInvalidConfig(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	prev, _ := h.store.Current()
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B"}
	h.core.validateErr = errors.New("bad")
	if _, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, true); err == nil {
		t.Fatal("invalid config must be rejected")
	}
	if cur, _ := h.store.Current(); cur.ID != prev.ID || len(h.store.List()) != 1 {
		t.Fatalf("current %+v, %d subscriptions", cur, len(h.store.List()))
	}
}
