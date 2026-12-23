package netinfo

import (
	"net/netip"
	"testing"
)

func TestIsPublicAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"203.0.113.9": true, "1.1.1.1": true, "2606:4700::1": true,
		"192.168.1.2": false, "10.0.0.1": false, "172.16.0.1": false,
		"100.64.0.1": false, "198.18.0.1": false, "169.254.1.1": false, "127.0.0.1": false, "0.0.0.0": false,
		"fe80::1": false, "fd00::1": false, "fdfe:dcba:9876::1": false, "::1": false,
	} {
		if got := isPublicAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("isPublicAddr(%s) = %v", addr, got)
		}
	}
	for _, a := range PublicAddrs() {
		if !isPublicAddr(a) {
			t.Errorf("PublicAddrs lists %v", a)
		}
	}
}
