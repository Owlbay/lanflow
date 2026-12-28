package core

import (
	"net/netip"
	"reflect"

	"gopkg.in/yaml.v3"
)

// TUNKeeper is implemented by a Runner whose core runs on a TUN that the
// system made for one config (a phone's VPN). KeepsTUN reports whether a core
// that runs the config runs can load next on that TUN; if not, only a new
// start gives it one that fits. With runs not known (nil) it cannot. A next
// that no TUN can be made for is left to the reload, which says why.
type TUNKeeper interface {
	KeepsTUN(runs, next []byte) bool
}

// SameTUN reports whether Mihomo keeps its TUN as it goes from one config to
// the other. It compares the whole tun section but for the keys written, which
// the system's VPN sets itself, and what Mihomo takes the addresses from: the
// first one of dns.fake-ip-range, and ipv6. Where any of it changes, Mihomo
// closes the system's descriptor and opens it again, which cannot work, and
// only its log tells (listener.ReCreateTun).
func SameTUN(a, b []byte, written ...string) bool {
	x, okA := tunOf(a, written)
	y, okB := tunOf(b, written)
	return okA && okB && reflect.DeepEqual(x, y)
}

type tunShape struct {
	section map[string]any
	inet4   netip.Addr
	ipv6    any // nil where the config leaves it to Mihomo
}

// tunInet4 is the first address of Mihomo's default dns.fake-ip-range.
var tunInet4 = netip.MustParseAddr("198.18.0.1")

func tunOf(config []byte, written []string) (t tunShape, ok bool) {
	var doc map[string]any
	if yaml.Unmarshal(config, &doc) != nil || doc == nil {
		return t, false
	}
	t = tunShape{section: map[string]any{}, inet4: tunInet4, ipv6: doc["ipv6"]}
	if tun, ok := doc["tun"].(map[string]any); ok {
		t.section = tun
	}
	for _, k := range written {
		delete(t.section, k)
	}
	if dns, ok := doc["dns"].(map[string]any); ok {
		if s, ok := dns["fake-ip-range"].(string); ok && s != "" {
			p, err := netip.ParsePrefix(s)
			if err != nil || !p.Addr().Is4() {
				return t, false
			}
			t.inet4 = p.Addr()
		}
	}
	return t, true
}
