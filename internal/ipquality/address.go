// Package ipquality reads what the 出口 IP sources answer and merges it
// into conclusions per address. Every "is this known or not" decision is
// made here: a field a source did not give stays nil or empty, it is never
// turned into 0 or "no".
//
// The package makes no requests and reads no database. The caller sends
// the requests over the path it chose and hands in the responses
// (Response), the local evidence (Evidence) and the clock. Results are
// status codes and data only, never text for the interface.
package ipquality

import "net/netip"

// specialUse are the blocks no exit can be seen from: private, loopback,
// link-local, documentation, benchmarking, translation and other reserved
// ranges of the IANA special-purpose registries.
var specialUse = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/3"), // multicast, reserved, broadcast
	netip.MustParsePrefix("2001::/23"),   // IETF protocols: Teredo, benchmarking, ORCHID
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), // 6to4
	netip.MustParsePrefix("3fff::/20"), // documentation
}

// globalV6 is the only IPv6 space allocated for global unicast.
var globalV6 = netip.MustParsePrefix("2000::/3")

// IsPublic reports whether addr can be the public address of an exit, and
// so may be sent to an external lookup.
func IsPublic(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if addr.Is6() && !globalV6.Contains(addr) {
		return false
	}
	for _, p := range specialUse {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}
