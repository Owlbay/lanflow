//go:build linux && !android

package netinfo

import (
	"context"
	"net"
	"os"
)

// physicalInterface walks the active default routes in /proc/net/route and
// picks the lowest-metric up, non-loopback, non-virtual interface.
func physicalInterface(parent context.Context) (Physical, error) {
	ctx, cancel := withBudget(parent)
	defer cancel()

	data, err := os.ReadFile(procNetRoutePath)
	if err != nil {
		return Physical{}, ErrNoPhysical
	}
	defs := linuxDefaultRoutes(parseProcNetRoute(string(data)))
	if len(defs) == 0 {
		return Physical{}, ErrNoPhysical
	}

	var cs []candidate
	for _, r := range defs {
		ifi, err := net.InterfaceByName(r.Iface)
		if err != nil || ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		tunnel := isFakeIPInterface(ifi)
		c := candidate{
			name:    ifi.Name,
			index:   ifi.Index,
			tunnel:  tunnel,
			metric:  r.Metric,
			gateway: r.Gateway,
		}
		cs = append(cs, c)
	}
	c, err := pickPhysical(cs)
	if err != nil {
		return Physical{}, err
	}
	c.dns = parseAddrs(linuxPhysicalDNS(ctx, c.name))
	return c.physical(), nil
}

// isFakeIPInterface reports whether ifi carries an address in 198.18.0.0/15
// (Mihomo / clash TUN fake-ip range).
func isFakeIPInterface(ifi *net.Interface) bool {
	addrs, err := ifi.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if v4 := ipn.IP.To4(); v4 != nil && v4[0] == 198 && v4[1]&0xFE == 18 {
			return true
		}
	}
	return false
}
