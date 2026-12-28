package perm

import (
	"context"
	"testing"
)

// The permission of the shortcuts is what the desktop last answered; asking
// again has them bound again.
func TestShortcutsItem(t *testing.T) {
	it := newShortcuts()
	ctx := context.Background()
	if st := it.Query(ctx); st != NotAsked {
		t.Fatalf("at first: %s", st)
	}
	it.answered("tun", true)
	it.unasked = func() []string { return []string{"tun"} } // not remembered yet
	if st := it.Query(ctx); st != Allowed {
		t.Fatalf("answered: %s", st)
	}
	it.unasked = func() []string { return []string{"mode"} }
	if st := it.Query(ctx); st != NotAsked {
		t.Fatalf("one yet to be asked about: %s", st)
	}
	it.unasked = nil
	it.answered("window", false)
	if st := it.Query(ctx); st != Denied {
		t.Fatalf("one declined: %s", st)
	}
	it.retry = func() bool { it.answered("window", true); return true }
	st, err := it.Request(ctx)
	if st != Allowed || err != nil {
		t.Fatalf("Request = %s, %v", st, err)
	}
	it.forget("tun")
	it.forget("window")
	if st := it.Query(ctx); st != NotAsked {
		t.Fatalf("none bound: %s", st)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	it.answered("tun", false)
	it.retry = func() bool { return false } // nothing to ask about
	if st, _ := it.Request(ctx); st != Denied {
		t.Fatalf("nothing asked: %s", st)
	}
	it.retry = func() bool { return true } // the desktop does not answer
	if st, _ := it.Request(gone); st != Denied {
		t.Fatalf("not answered: %s", st)
	}
}
