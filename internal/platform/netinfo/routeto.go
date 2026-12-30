package netinfo

//lint:file-ignore U1000 some of this file is used on other platforms only.

import (
	"context"
	"errors"
	"net"
	"net/netip"
)

// Route is the way the system takes to an address.
type Route struct {
	Interface string // its name, as OtherTUN has it
	TUN       bool   // it belongs to a TUN or VPN
}

var errNoRouteLookup = errors.New("the route cannot be looked up on this system")

// RouteTo asks the system which interface leads to addr. Nothing is sent. It
// fails rather than guess, also when there is no route.
func RouteTo(parent context.Context, addr netip.Addr) (Route, error) {
	ctx, cancel := withBudget(parent)
	defer cancel()
	return routeTo(ctx, addr.Unmap())
}

// PublicAddrs lists the public addresses of this machine's interfaces that
// are up, temporary IPv6 ones included.
func PublicAddrs() []netip.Addr {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(ipn.IP); ok && isPublicAddr(ip.Unmap()) {
					out = append(out, ip.Unmap())
				}
			}
		}
	}
	return out
}

var (
	carrierNAT = netip.MustParsePrefix("100.64.0.0/10")
	benchmark  = netip.MustParsePrefix("198.18.0.0/15") // a TUN's own address and Fake-IPs
	globalV6   = netip.MustParsePrefix("2000::/3")
)

func isPublicAddr(a netip.Addr) bool {
	if a.Is6() {
		return globalV6.Contains(a)
	}
	return a.IsGlobalUnicast() && !a.IsPrivate() && !carrierNAT.Contains(a) && !benchmark.Contains(a)
}

// sourceInterface is the interface the system would send from to addr, found
// by the local address it picks for a UDP socket (nothing is sent). Two
// interfaces with that address cannot be told apart.
func sourceInterface(ctx context.Context, addr netip.Addr) (string, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", netip.AddrPortFrom(addr, 9).String())
	if err != nil {
		return "", err
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return "", errNoRouteLookup
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	name := ""
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			return "", err
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.Equal(local.IP) {
				if name != "" && name != ifi.Name {
					return "", errors.New("two interfaces have the address " + local.IP.String())
				}
				name = ifi.Name
			}
		}
	}
	if name == "" {
		return "", errors.New("no interface has the address " + local.IP.String())
	}
	return name, nil
}
