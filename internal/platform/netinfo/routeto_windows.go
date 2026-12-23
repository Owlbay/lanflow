//go:build windows

package netinfo

import (
	"context"
	"errors"
	"net/netip"

	"golang.org/x/sys/windows"
)

func routeTo(_ context.Context, addr netip.Addr) (Route, error) {
	var sa windows.Sockaddr
	if addr.Is6() {
		sa = &windows.SockaddrInet6{Addr: addr.As16()}
	} else {
		sa = &windows.SockaddrInet4{Addr: addr.As4()}
	}
	var index uint32
	if err := windows.GetBestInterfaceEx(sa, &index); err != nil {
		return Route{}, err
	}
	adapters, err := listAdapters()
	if err != nil {
		return Route{}, err
	}
	for _, a := range adapters {
		if addr.Is4() && a.index == index || addr.Is6() && a.ipv6Index == index {
			return Route{Interface: tunDisplayName(a), TUN: a.vpn}, nil
		}
	}
	return Route{}, errors.New("no adapter leads to " + addr.String())
}
