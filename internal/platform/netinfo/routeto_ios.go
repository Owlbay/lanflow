//go:build ios

package netinfo

import (
	"context"
	"net/netip"
)

// routeTo asks with a socket: iOS lets no app read the routing table.
func routeTo(ctx context.Context, addr netip.Addr) (Route, error) {
	name, err := sourceInterface(ctx, addr)
	if err != nil {
		return Route{}, err
	}
	return Route{Interface: name, TUN: isTunnelName(name)}, nil
}
