package ipregistry

import "net/netip"

// accept normalises addr and reports whether it may be asked about.
func (c *Client) accept(addr netip.Addr) (netip.Addr, bool) {
	if !addr.IsValid() || addr.Zone() != "" {
		return addr, false
	}
	addr = addr.Unmap()
	return addr, c.public(addr)
}
