//go:build linux && !android

package netinfo

import (
	"context"
	"net/netip"
)

// routeTo asks with a socket: Mihomo's TUN takes over with policy rules and
// a table of its own, which /proc/net/route does not show.
func routeTo(ctx context.Context, addr netip.Addr) (Route, error) {
	name, err := sourceInterface(ctx, addr)
	if err != nil {
		return Route{}, err
	}
	return Route{Interface: name, TUN: isLinuxTUNName(name)}, nil
}
