package perm

import (
	"context"
	"slices"
	"testing"
)

// TestMissingItem: a permission this system does not ask for is not needed,
// and asking for it does nothing.
func TestMissingItem(t *testing.T) {
	ctx := context.Background()
	for _, id := range All {
		if s := (Items{}).Query(ctx, id); s != NotNeeded {
			t.Errorf("%s: %s", id, s)
		}
		if s, err := (Items{}).Request(ctx, id); s != NotNeeded || err != nil {
			t.Errorf("%s: asked: %s, %v", id, s, err)
		}
		if err := (Items{}).OpenSettings(ctx, id); err == nil {
			t.Errorf("%s: its settings opened", id)
		}
	}
}

// TestStates: what may be asked for, and what the user can do something about.
func TestStates(t *testing.T) {
	for s, want := range map[State][3]bool{
		NotAsked: {true, true}, Denied: {true, true}, Dismissed: {true, true}, Unknown: {true, true},
		Blocked: {false, true},
		Allowed: {2: true}, NotNeeded: {2: true},
		Restricted: {}, Unsupported: {},
	} {
		if got := [3]bool{s.CanAsk(), s.UserCanGive(), s.Given()}; got != want {
			t.Errorf("%s: can ask, user can give, given = %v, want %v", s, got, want)
		}
	}
}

// TestOps: each belongs to a permission, and none is called like one: both
// are what a notice is about.
func TestOps(t *testing.T) {
	for _, op := range Ops {
		if !Known(op.Permission()) || Known(ID(op)) {
			t.Errorf("%s belongs to %q", op, op.Permission())
		}
	}
	if id := Op("x").Permission(); id != "" {
		t.Errorf("an unknown one belongs to %q", id)
	}
}

// TestFake: the fake keeps what the other tests count.
func TestFake(t *testing.T) {
	ctx := context.Background()
	f := NewFake(NotAsked)
	m := f.Items()
	if s, err := m.Request(ctx, VPN); s != Allowed || err != nil || m.Query(ctx, VPN) != Allowed {
		t.Fatalf("allowed: %s, %v, then %s", s, err, m.Query(ctx, VPN))
	}
	f.Answer = func(context.Context, ID) (State, error) { return Dismissed, nil }
	if s, _ := m.Request(ctx, Location); s != Dismissed || m.Query(ctx, Location) != NotAsked {
		t.Fatalf("a prompt closed without an answer changed it: %s, then %s", s, m.Query(ctx, Location))
	}
	if err := f.Do(ctx, RegisterCore); err != ErrCanceled {
		t.Fatalf("an operation the user closed the prompt of: %v", err)
	}
	_ = m.OpenSettings(ctx, Location)
	if !slices.Equal(f.Requests(), []ID{VPN, Location, ID(RegisterCore)}) || !slices.Equal(f.Opened(), []ID{Location}) || f.MostAtOnce() != 1 {
		t.Fatalf("requests %v, opened %v, at once %d", f.Requests(), f.Opened(), f.MostAtOnce())
	}
}
