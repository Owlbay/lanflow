package netinfo

import (
	"context"
	"strings"
)

// V6Route is where the machine's IPv6 default route points. Interface is
// the physical interface that carries an IPv6 default route (one that is
// neither physical nor a TUN, a bridge say, when there is no other), "" when
// there is none; ViaTUN reports that a TUN owns ::/0, either as a
// plain default route or through the split-default routes TUN clients
// such as Mihomo install (::/1 + 8000::/1, or 100::/8 … 8000::/1), so every
// off-link IPv6 connection enters it. The leak check uses the pair: an
// Interface with ViaTUN false while Lanflow's TUN is on means IPv6 bypasses
// the TUN. TUN is the interface of the most specific of those routes, which
// is the one that gets the connections. Known is false when the table could
// not be read: the rest says nothing then.
type V6Route struct {
	Known     bool
	Interface string
	ViaTUN    bool
	TUN       string
}

// v6Table collects a V6Route from the rows of a routing table.
type v6Table struct {
	r     V6Route
	bits  int    // the length of the prefix of r.TUN's route
	other string // an interface that is neither physical nor a TUN
}

// tun adds a route through a TUN for a prefix of that many bits.
func (t *v6Table) tun(name string, bits int) {
	if !t.r.ViaTUN || bits > t.bits {
		t.r.ViaTUN, t.r.TUN, t.bits = true, name, bits
	}
}

func (t *v6Table) route() V6Route {
	if t.r.Interface == "" {
		t.r.Interface = t.other
	}
	return t.r
}

// IPv6Route reads the IPv6 routing table (netstat on macOS, the IP helper
// on Windows). The zero value when it cannot be read or the platform has no
// reader.
func IPv6Route(ctx context.Context) V6Route { return ipv6Route(ctx) }

// v6SplitDefaults are destinations that, through a TUN, cover public IPv6
// without replacing the default route (netstat notation).
var v6SplitDefaults = map[string]int{"::/1": 1, "2000::/3": 3, "8000::/1": 1}

// parseDarwinV6Routes reads `netstat -rn -f inet6`: Destination, Gateway,
// Flags, Netif. Interface-scoped routes (flag I, e.g. every utun's own
// "default fe80::%utunN") do not count.
func parseDarwinV6Routes(out string) V6Route {
	var t v6Table
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		dst, flags, netif := f[0], f[2], f[3]
		if strings.Contains(flags, "I") {
			continue
		}
		bits, split := v6SplitDefaults[dst]
		switch {
		case isDarwinTUNName(netif):
			if dst == "default" || split {
				t.tun(netif, bits)
			}
		case dst != "default":
		case isTunnelName(netif):
			t.other = netif
		case t.r.Interface == "":
			t.r.Interface = netif
		}
	}
	return t.route()
}

// parseWindowsV6Routes reads the "IPv6 Route Table" of `route print -6`:
// If, Metric, Network Destination, Gateway. A TUN's default is on-link on
// its adapter; a physical adapter's default has the router's link-local
// address as its gateway. Interface is reported as the adapter index.
func parseWindowsV6Routes(out string) V6Route {
	var t v6Table
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		dst, gw := f[2], f[3]
		bits, split := v6SplitDefaults[dst]
		if dst != "::/0" && !split {
			continue
		}
		if strings.EqualFold(gw, "On-link") || gw == "在链路上" {
			t.tun("if#"+f[0], bits)
		} else if dst == "::/0" && t.r.Interface == "" {
			t.r.Interface = "if#" + f[0]
		}
	}
	return t.route()
}
