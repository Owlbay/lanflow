//go:build linux

package netx

import (
	"errors"
	"fmt"
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

// Injectable hooks for unit tests.
var (
	linuxInterfaceByIndex = net.InterfaceByIndex
	linuxBindToDevice     = func(fd int, device string) error { return unix.BindToDevice(fd, device) }
	linuxBindSockaddr     = unix.Bind
)

// bindToInterface binds fd to the physical interface identified by index.
// It tries SO_BINDTODEVICE first (which pins the egress interface directly
// when CAP_NET_RAW is held or allowed by the kernel) and gracefully falls
// back to binding the socket's source IP address on that interface when
// unprivileged (EPERM/EACCES).
func bindToInterface(network, _ string, fd uintptr, index int) error {
	switch network {
	case "tcp4", "udp4", "tcp6", "udp6":
	default:
		return fmt.Errorf("unsupported network %q", network)
	}
	ifi, err := linuxInterfaceByIndex(index)
	if err != nil {
		return fmt.Errorf("interface #%d: %w", index, err)
	}
	if err := linuxBindToDevice(int(fd), ifi.Name); err == nil {
		return nil
	} else if !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EACCES) {
		return fmt.Errorf("SO_BINDTODEVICE %s: %w", ifi.Name, err)
	} else {
		addrs, aerr := ifi.Addrs()
		if aerr != nil {
			return fmt.Errorf("SO_BINDTODEVICE %s: %w (addrs: %v)", ifi.Name, err, aerr)
		}
		sa, ok := selectInterfaceSockaddr(addrs, network, index, ifi.Flags&net.FlagLoopback != 0)
		if !ok {
			return fmt.Errorf("SO_BINDTODEVICE %s: %w (no usable %s source address)", ifi.Name, err, network)
		}
		if berr := linuxBindSockaddr(int(fd), sa); berr != nil {
			return fmt.Errorf("bind source IP on %s: %w", ifi.Name, berr)
		}
		return nil
	}
}

// selectInterfaceSockaddr chooses a local bind sockaddr for network from
// an interface's addresses: IPv4 for tcp4/udp4, global unicast IPv6
// (falling back to link-local IPv6 with ZoneId) for tcp6/udp6.
func selectInterfaceSockaddr(addrs []net.Addr, network string, index int, allowLoopback bool) (unix.Sockaddr, bool) {
	wantV4 := network == "tcp4" || network == "udp4"
	var fallbackV6 netip.Addr
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		addr, ok := netip.AddrFromSlice(ipn.IP)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.IsUnspecified() || (!allowLoopback && addr.IsLoopback()) {
			continue
		}
		if wantV4 {
			if addr.Is4() {
				return &unix.SockaddrInet4{Addr: addr.As4()}, true
			}
			continue
		}
		if !addr.Is6() {
			continue
		}
		if !addr.IsLinkLocalUnicast() {
			return &unix.SockaddrInet6{Addr: addr.As16()}, true
		}
		if !fallbackV6.IsValid() {
			fallbackV6 = addr
		}
	}
	if !wantV4 && fallbackV6.IsValid() {
		return &unix.SockaddrInet6{Addr: fallbackV6.As16(), ZoneId: uint32(index)}, true
	}
	return nil, false
}
