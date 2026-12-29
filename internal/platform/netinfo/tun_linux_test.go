//go:build linux && !android

package netinfo

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func TestLinuxOtherTUN(t *testing.T) {
	plainProc := func() (string, error) {
		return "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
			"enp92s0\t00000000\t0105A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
			"Meta\t000012C6\t00000000\t0001\t0\t0\t0\tFCFFFFFF\t0\t0\t0\n", nil
	}
	splitTUNProc := func() (string, error) {
		return "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
			"enp92s0\t00000000\t0105A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
			"tun0\t00000000\t00000000\t0001\t0\t0\t0\t00000080\t0\t0\t0\n", nil
	}

	t.Run("policy-routed TUN detected even when absent from main table", func(t *testing.T) {
		lookup := func(_ context.Context, _ netip.Addr) (Route, error) {
			return Route{Interface: "Meta", TUN: true}, nil
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, plainProc); !ok || name != "Meta" {
			t.Fatalf("got (%q, %v), want (Meta, true)", name, ok)
		}
	})

	t.Run("second probe detects TUN when first probe is excluded", func(t *testing.T) {
		lookup := func(_ context.Context, a netip.Addr) (Route, error) {
			if a == netip.MustParseAddr("1.1.1.1") {
				return Route{Interface: "enp92s0", TUN: false}, nil
			}
			return Route{Interface: "Lanflow", TUN: true}, nil
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, plainProc); !ok || name != "Lanflow" {
			t.Fatalf("got (%q, %v), want (Lanflow, true)", name, ok)
		}
	})

	t.Run("falls back to /proc/net/route when socket lookup fails", func(t *testing.T) {
		lookup := func(context.Context, netip.Addr) (Route, error) {
			return Route{}, errors.New("network unreachable")
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, splitTUNProc); !ok || name != "tun0" {
			t.Fatalf("got (%q, %v), want (tun0, true)", name, ok)
		}
	})

	t.Run("plain physical route reports no TUN", func(t *testing.T) {
		lookup := func(context.Context, netip.Addr) (Route, error) {
			return Route{Interface: "enp92s0", TUN: false}, nil
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, plainProc); ok {
			t.Fatalf("got (%q, %v), want none", name, ok)
		}
	})
}
