//go:build darwin && !ios

package netinfo

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func TestRouteToDarwin(t *testing.T) {
	old := runCommand
	t.Cleanup(func() { runCommand = old })
	for _, c := range []struct {
		name, addr, out string
		err             error
		args            []string
		want            Route
	}{
		{"physical", "1.1.1.1", "   route to: 1.1.1.1\ndestination: default\n    gateway: 192.168.1.1\n  interface: en0\n", nil, []string{"-n", "get", "1.1.1.1"}, Route{Interface: "en0"}},
		{"tun", "::ffff:1.1.1.1", "   route to: 1.1.1.1\n  interface: utun1700\n", nil, []string{"-n", "get", "1.1.1.1"}, Route{Interface: "utun1700", TUN: true}},
		{"ipv6", "2606:4700::1", "  interface: utun5\n", nil, []string{"-n", "get", "-inet6", "2606:4700::1"}, Route{Interface: "utun5", TUN: true}},
		{"no route", "2606:4700::1", "route: writing to routing socket: not in table\n", nil, []string{"-n", "get", "-inet6", "2606:4700::1"}, Route{}},
		{"command failed", "1.1.1.1", "", errors.New("exit status 1"), []string{"-n", "get", "1.1.1.1"}, Route{}},
	} {
		runCommand = func(_ context.Context, name string, args ...string) (string, error) {
			if name != "route" || !slices.Equal(args, c.args) {
				t.Errorf("%s: ran %s %v", c.name, name, args)
			}
			return c.out, c.err
		}
		got, err := RouteTo(context.Background(), netip.MustParseAddr(c.addr))
		if got != c.want || (err != nil) != (c.want == Route{}) {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
}
