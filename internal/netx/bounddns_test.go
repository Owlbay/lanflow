package netx

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"lanflow/internal/platform/netinfo"
)

// The query goes out bound, to the server asked for, and its answer is
// returned whatever it is: a Fake-IP tells the caller who answered.
func TestBoundLookup4(t *testing.T) {
	var binds atomic.Int32
	stubBind(t, func(_, _ string, _ uintptr, index int) error {
		if index != 3 {
			t.Errorf("bound to interface %d", index)
		}
		binds.Add(1)
		return nil
	})
	for _, want := range []string{"203.0.113.7", "198.18.0.42"} {
		b := newBound(netinfo.Physical{Index: 3}, []netip.AddrPort{fakeDNS(t, want)})
		if got, err := b.lookup4(context.Background(), "trace.example.test"); err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("lookup4 = %v, %v, want %s", got, err, want)
		}
	}
	if binds.Load() == 0 {
		t.Fatal("the query was not bound")
	}
}

// Without a bound socket there is no query.
func TestBoundLookup4NoFallback(t *testing.T) {
	stubBind(t, func(string, string, uintptr, int) error { return errors.New("no such interface") })
	b := newBound(netinfo.Physical{Index: 3}, []netip.AddrPort{fakeDNS(t, "203.0.113.7")})
	if got, err := b.lookup4(context.Background(), "trace.example.test"); err == nil {
		t.Fatalf("lookup4 = %v, want an error", got)
	}
	if _, err := PhysicalLookup(context.Background(), "dns.example.test:53", "trace.example.test"); err == nil {
		t.Fatal("a server that is no address must fail")
	}
}
