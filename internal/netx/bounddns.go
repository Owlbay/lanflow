package netx

import (
	"context"
	"net"
	"net/netip"

	"lanflow/internal/platform/netinfo"
)

// PhysicalLookup asks the DNS server at server ("host:port", an address) for
// host's IPv4 addresses over the physical interface. A TUN takes over every
// plain DNS query and answers it itself; this one passes it by, so the
// answer is the server's. It fails, rather than ask unbound, when there is
// no physical interface.
func PhysicalLookup(ctx context.Context, server, host string) ([]string, error) {
	ap, err := netip.ParseAddrPort(server)
	if err != nil {
		return nil, err
	}
	ifc, err := netinfo.PhysicalInterface(ctx)
	if err != nil {
		return nil, err
	}
	return newBound(ifc, []netip.AddrPort{ap}).lookup4(ctx, host)
}

// lookup4 returns what the first resolver answers, whatever it is.
func (b *bound) lookup4(ctx context.Context, host string) ([]string, error) {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return b.dialer.DialContext(ctx, network, b.servers[0].String())
	}}
	ips, err := r.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, ip.Unmap().String())
	}
	return out, nil
}
