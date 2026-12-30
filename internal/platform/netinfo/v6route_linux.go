//go:build linux && !android

package netinfo

import (
	"context"
	"net/netip"
	"os"
)

const procNetIPv6RoutePath = "/proc/net/ipv6_route"

var linuxV6Probes = []netip.Addr{
	netip.MustParseAddr("2606:4700::1"),
	netip.MustParseAddr("2001:4860:4860::8888"),
}

func ipv6Route(parent context.Context) V6Route {
	ctx, cancel := withBudget(parent)
	defer cancel()
	return linuxIPv6Route(ctx, routeTo, func() (string, error) {
		data, err := os.ReadFile(procNetIPv6RoutePath)
		if err != nil {
			return "", err
		}
		return string(data), nil
	})
}

// linuxIPv6Route combines kernel policy-routing lookups (which honor ip -6 rule
// tables) with /proc/net/ipv6_route (which provides the underlying physical
// default interface and a fallback when no IPv6 socket route resolves).
func linuxIPv6Route(ctx context.Context, lookup func(context.Context, netip.Addr) (Route, error), readProc func() (string, error)) V6Route {
	var r V6Route
	if readProc != nil {
		if data, err := readProc(); err == nil {
			r = parseProcNetIPv6Route(data)
			r.Known = true
		}
	}
	if lookup == nil || ctx.Err() != nil {
		return r
	}
	anyOK := false
	for _, addr := range linuxV6Probes {
		if ctx.Err() != nil {
			break
		}
		rt, err := lookup(ctx, addr)
		if err != nil {
			continue
		}
		anyOK = true
		r.Known = true
		if rt.TUN {
			r.ViaTUN = true
			r.TUN = rt.Interface
			return r
		}
		if r.Interface == "" && rt.Interface != "" {
			r.Interface = rt.Interface
		}
	}
	if anyOK {
		// Policy routing confirmed IPv6 traffic leaves via a non-TUN interface,
		// overriding any lower-priority TUN route flattened into /proc/net/ipv6_route.
		r.ViaTUN = false
		r.TUN = ""
	}
	return r
}
