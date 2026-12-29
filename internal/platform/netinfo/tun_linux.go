//go:build linux && !android

package netinfo

import (
	"context"
	"net/netip"
	"os"
)

// linuxTUNProbes are public IPv4 destinations used to query the kernel's
// routing decision, including policy routing tables (ip rule) that
// /proc/net/route does not expose. Probing two addresses ensures a single-IP
// exclusion (such as aTrust/coexist) still detects an active TUN.
var linuxTUNProbes = []netip.Addr{
	netip.MustParseAddr("1.1.1.1"),
	netip.MustParseAddr("8.8.8.8"),
}

func otherTUN(ctx context.Context) (string, bool) {
	return linuxOtherTUN(ctx, routeTo, func() (string, error) {
		data, err := os.ReadFile(procNetRoutePath)
		if err != nil {
			return "", err
		}
		return string(data), nil
	})
}

func linuxOtherTUN(ctx context.Context, lookup func(context.Context, netip.Addr) (Route, error), readProc func() (string, error)) (string, bool) {
	if lookup != nil {
		for _, addr := range linuxTUNProbes {
			if r, err := lookup(ctx, addr); err == nil && r.TUN {
				return r.Interface, true
			}
		}
	}
	if readProc != nil {
		if data, err := readProc(); err == nil {
			return parseLinuxTUNRoute(data)
		}
	}
	return "", false
}
