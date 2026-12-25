package perm

import "testing"

func TestLoginItemState(t *testing.T) {
	for _, c := range []struct {
		present, off bool
		want         State
	}{{false, false, NotNeeded}, {true, false, Allowed}, {true, true, Blocked}} {
		if got := loginItemState(c.present, c.off); got != c.want {
			t.Errorf("loginItemState(%v, %v) = %s, want %s", c.present, c.off, got, c.want)
		}
	}
}
