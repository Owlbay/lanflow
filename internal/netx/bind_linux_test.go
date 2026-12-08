//go:build linux

package netx

import (
	"net"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSelectInterfaceSockaddr(t *testing.T) {
	addrs := []net.Addr{
		&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
		&net.IPNet{IP: net.ParseIP("192.168.1.42"), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("fe80::1"), Mask: net.CIDRMask(64, 128)},
		&net.IPNet{IP: net.ParseIP("2001:db8::5"), Mask: net.CIDRMask(64, 128)},
	}
	sa4, ok := selectInterfaceSockaddr(addrs, "tcp4", 2, false)
	if !ok {
		t.Fatal("expected IPv4 sockaddr")
	}
	if v4, ok := sa4.(*unix.SockaddrInet4); !ok || v4.Addr != [4]byte{192, 168, 1, 42} {
		t.Fatalf("sa4 = %#v", sa4)
	}

	sa6, ok := selectInterfaceSockaddr(addrs, "udp6", 2, false)
	if !ok {
		t.Fatal("expected IPv6 sockaddr")
	}
	if v6, ok := sa6.(*unix.SockaddrInet6); !ok || v6.ZoneId != 0 || v6.Addr[0] != 0x20 || v6.Addr[15] != 0x05 {
		t.Fatalf("sa6 = %#v", sa6)
	}

	// Link-local fallback includes ZoneId.
	llOnly := []net.Addr{
		&net.IPNet{IP: net.ParseIP("fe80::2"), Mask: net.CIDRMask(64, 128)},
	}
	saLL, ok := selectInterfaceSockaddr(llOnly, "tcp6", 7, false)
	if !ok {
		t.Fatal("expected link-local IPv6 sockaddr")
	}
	if v6, ok := saLL.(*unix.SockaddrInet6); !ok || v6.ZoneId != 7 {
		t.Fatalf("saLL = %#v", saLL)
	}
}

func TestBindToInterfaceLinuxPrivilegedAndFallback(t *testing.T) {
	oldIfi, oldDev, oldBind := linuxInterfaceByIndex, linuxBindToDevice, linuxBindSockaddr
	t.Cleanup(func() {
		linuxInterfaceByIndex, linuxBindToDevice, linuxBindSockaddr = oldIfi, oldDev, oldBind
	})

	// Privileged SO_BINDTODEVICE succeeds directly without calling Bind.
	var gotDev string
	bindCalled := false
	linuxInterfaceByIndex = func(index int) (*net.Interface, error) {
		return &net.Interface{Index: index, Name: "eth0", Flags: net.FlagUp}, nil
	}
	linuxBindToDevice = func(_ int, dev string) error {
		gotDev = dev
		return nil
	}
	linuxBindSockaddr = func(int, unix.Sockaddr) error {
		bindCalled = true
		return nil
	}
	if err := bindToInterface("tcp4", "", 10, 2); err != nil {
		t.Fatal(err)
	}
	if gotDev != "eth0" || bindCalled {
		t.Fatalf("gotDev=%q bindCalled=%v", gotDev, bindCalled)
	}

	// Unsupported network returns error before touching syscalls.
	if err := bindToInterface("unix", "", 10, 2); err == nil {
		t.Fatal("expected unsupported network error")
	}
}
