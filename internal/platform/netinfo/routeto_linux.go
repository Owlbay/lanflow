//go:build linux && !android

package netinfo

import (
	"context"
	"net"
	"net/netip"
	"os"
)

// routeTo asks with a socket: Mihomo's TUN takes over with policy rules and
// a table of its own, which /proc/net/route does not show.
func routeTo(ctx context.Context, addr netip.Addr) (Route, error) {
	name, err := sourceInterface(ctx, addr)
	if err != nil {
		return Route{}, err
	}
	return Route{Interface: name, TUN: isLinuxTUNInterface(name)}, nil
}

// isLinuxTUNInterface reports whether name is a Linux TUN/VPN interface:
// by known name prefix, kernel TUN/TAP sysfs marker (/sys/class/net/<name>/tun_flags),
// or Mihomo's 198.18.0.0/15 fake-ip interface address.
func isLinuxTUNInterface(name string) bool {
	if isLinuxTUNName(name) {
		return true
	}
	if _, err := os.Stat("/sys/class/net/" + name + "/tun_flags"); err == nil {
		return true
	}
	if ifi, err := net.InterfaceByName(name); err == nil && isFakeIPInterface(ifi) {
		return true
	}
	return false
}
