//go:build linux && !android

package netinfo

import (
	"context"
	"net/netip"
	"os"
)

// linuxTUNProbes are two public IPv4 destinations — one in 0.0.0.0/1 and one
// in 128.0.0.0/1 — used to query the kernel's routing decision, including
// policy routing tables (ip rule) that /proc/net/route does not expose.
// Avoiding common DNS resolver IPs (1.1.1.1 / 8.8.8.8) reduces the chance of
// hitting user-configured route exclusions.
var linuxTUNProbes = []netip.Addr{
	netip.MustParseAddr("104.16.0.1"),
	netip.MustParseAddr("142.250.0.1"),
}

func otherTUN(parent context.Context) (string, bool) {
	ctx, cancel := withBudget(parent)
	defer cancel()
	return linuxOtherTUN(ctx, routeTo, func() (string, error) {
		data, err := os.ReadFile(procNetRoutePath)
		if err != nil {
			return "", err
		}
		return string(data), nil
	})
}

func linuxOtherTUN(ctx context.Context, lookup func(context.Context, netip.Addr) (Route, error), readProc func() (string, error)) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	anyOK := false
	if lookup != nil {
		for _, addr := range linuxTUNProbes {
			if ctx.Err() != nil {
				return "", false
			}
			r, err := lookup(ctx, addr)
			if err != nil {
				continue
			}
			anyOK = true
			if r.TUN {
				return r.Interface, true
			}
		}
	}
	// Only fall back to /proc/net/route when socket lookups could not query
	// the kernel's routing engine: if the kernel already answered for public
	// destinations via a physical interface, a higher-metric idle TUN default
	// in the main table must not trigger a false conflict.
	if !anyOK && readProc != nil && ctx.Err() == nil {
		if data, err := readProc(); err == nil {
			return parseLinuxTUNRoute(data)
		}
	}
	return "", false
}
