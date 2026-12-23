//go:build darwin && !ios

package netinfo

import (
	"context"
	"errors"
	"net/netip"
)

func routeTo(ctx context.Context, addr netip.Addr) (Route, error) {
	args := []string{"-n", "get", addr.String()}
	if addr.Is6() {
		args = []string{"-n", "get", "-inet6", addr.String()}
	}
	out, err := runCommand(ctx, "route", args...)
	if err != nil {
		return Route{}, err
	}
	name := parseRouteDefault(out).Interface
	if name == "" {
		return Route{}, errors.New("no route to " + addr.String())
	}
	return Route{Interface: name, TUN: isDarwinTUNName(name)}, nil
}
