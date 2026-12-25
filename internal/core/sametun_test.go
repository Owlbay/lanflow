package core

import "testing"

func TestSameTUN(t *testing.T) {
	const base = "mode: rule\nipv6: true\ntun: {enable: true, mtu: 1500, udp-timeout: 60}\ndns: {fake-ip-range: 198.18.0.1/16}\n"
	for name, c := range map[string]struct {
		a, b string
		want bool
	}{
		"itself":              {base, base, true},
		"another mode":        {base, "mode: global\nipv6: true\ntun: {udp-timeout: 60, enable: true, mtu: 1500}\n", true},
		"key written":         {base, "ipv6: true\ntun: {mtu: 9000, udp-timeout: 60}\n", true},
		"key changed":         {base, "ipv6: true\ntun: {udp-timeout: 61}\n", false},
		"key gone":            {base, "ipv6: true\ntun: {}\n", false},
		"IPv6":                {base, "ipv6: false\ntun: {udp-timeout: 60}\n", false},
		"IPv6 not said":       {base, "tun: {udp-timeout: 60}\n", false},
		"range":               {"dns: {fake-ip-range: 10.7.0.1/16}", "dns: {}", false},
		"range, same address": {"dns: {fake-ip-range: 198.18.0.1/15}", "tun:\n", true},
		"range not one":       {"dns: {fake-ip-range: x}", "dns: {fake-ip-range: x}", false},
		"range of IPv6":       {"dns: {fake-ip-range: 'fc00::/18'}", "dns: {fake-ip-range: 'fc00::/18'}", false},
		"not known":           {"", base, false},
		"not YAML":            {"][", "][", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := SameTUN([]byte(c.a), []byte(c.b), "enable", "mtu"); got != c.want {
				t.Errorf("got %v", got)
			}
			if got := SameTUN([]byte(c.b), []byte(c.a), "enable", "mtu"); got != c.want {
				t.Errorf("the other way: %v", got)
			}
		})
	}
}
