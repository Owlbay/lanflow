//go:build linux && !android

package netinfo

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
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
			"tun0\t00000000\t00000000\t0001\t0\t0\t1000\t00000080\t0\t0\t0\n", nil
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
			if a == linuxTUNProbes[0] {
				return Route{Interface: "enp92s0", TUN: false}, nil
			}
			return Route{Interface: "Lanflow", TUN: true}, nil
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, plainProc); !ok || name != "Lanflow" {
			t.Fatalf("got (%q, %v), want (Lanflow, true)", name, ok)
		}
	})

	t.Run("socket lookup physical does not false-positive on idle TUN in main table", func(t *testing.T) {
		lookup := func(context.Context, netip.Addr) (Route, error) {
			return Route{Interface: "enp92s0", TUN: false}, nil
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, splitTUNProc); ok {
			t.Fatalf("got (%q, %v), want none when kernel routes via physical", name, ok)
		}
	})

	t.Run("falls back to /proc/net/route when all socket lookups fail", func(t *testing.T) {
		lookup := func(context.Context, netip.Addr) (Route, error) {
			return Route{}, errors.New("network unreachable")
		}
		if name, ok := linuxOtherTUN(context.Background(), lookup, splitTUNProc); !ok || name != "tun0" {
			t.Fatalf("got (%q, %v), want (tun0, true)", name, ok)
		}
	})

	t.Run("cancelled context returns false immediately", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		lookup := func(context.Context, netip.Addr) (Route, error) {
			t.Fatal("lookup must not run on cancelled ctx")
			return Route{}, nil
		}
		if name, ok := linuxOtherTUN(ctx, lookup, splitTUNProc); ok || name != "" {
			t.Fatalf("got (%q, %v), want none", name, ok)
		}
	})
}

func TestLinuxIPv6Route(t *testing.T) {
	// Line 1: source-specific default route (f[3]=7e) on Lanflow — must be ignored by /proc parser.
	// Line 2: global default route on physical enp92s0.
	// Line 3: global default route on lower-priority table for wg0.
	procV6 := func() (string, error) {
		return "00000000000000000000000000000000 00 fdfedcba987600000000000000000000 7e 00000000000000000000000000000000 00000400 00000001 00000000 00000003 Lanflow\n" +
			"00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000005 00000064 00000001 00000000 00000003 enp92s0\n" +
			"00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 00000400 00000001 00000000 00000003 wg0\n", nil
	}

	t.Run("policy routing TUN wins", func(t *testing.T) {
		lookup := func(context.Context, netip.Addr) (Route, error) {
			return Route{Interface: "Lanflow", TUN: true}, nil
		}
		got := linuxIPv6Route(context.Background(), lookup, procV6)
		if !got.Known || !got.ViaTUN || got.TUN != "Lanflow" || got.Interface != "enp92s0" {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("policy routing physical overrides inactive table TUN in /proc", func(t *testing.T) {
		lookup := func(context.Context, netip.Addr) (Route, error) {
			return Route{Interface: "enp92s0", TUN: false}, nil
		}
		got := linuxIPv6Route(context.Background(), lookup, procV6)
		if !got.Known || got.ViaTUN || got.TUN != "" || got.Interface != "enp92s0" {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestResolvectlEffectiveAndPhysicalDNS(t *testing.T) {
	dnsOut := `Global:
Link 3 (wlp0s20f3): 114.114.114.114
Link 4 (tailscale0): 100.100.100.100 fd7a:115c:a1e0::53
Link 2 (enp92s0): 192.168.5.1 fe80::5%2
Link 9 (Lanflow): 198.18.0.2 fdfe:dcba:9876::2
`
	domainOut := `Global:
Link 3 (wlp0s20f3):
Link 4 (tailscale0): tail010e8f.ts.net ~ts.net
Link 2 (enp92s0):
Link 9 (Lanflow): ~.
`
	gotEff := parseResolvectlEffectiveDNS(dnsOut, domainOut, "enp92s0")
	wantEff := []string{"198.18.0.2", "fdfe:dcba:9876::2"}
	if !reflect.DeepEqual(gotEff, wantEff) {
		t.Fatalf("effective DNS = %v, want %v", gotEff, wantEff)
	}

	gotPhys := parseResolvectlPhysicalDNS(dnsOut, "enp92s0")
	wantPhys := []string{"192.168.5.1", "fe80::5"}
	if !reflect.DeepEqual(gotPhys, wantPhys) {
		t.Fatalf("physical DNS = %v, want %v", gotPhys, wantPhys)
	}

	// Fallback when requested iface has no DNS: must skip tailscale0 and Lanflow.
	gotFallback := parseResolvectlPhysicalDNS(`Global:
Link 4 (tailscale0): 100.100.100.100
Link 9 (Lanflow): 198.18.0.2
Link 3 (wlp0s20f3): 114.114.114.114
`, "enp92s0")
	if !reflect.DeepEqual(gotFallback, []string{"114.114.114.114"}) {
		t.Fatalf("physical fallback DNS = %v, want [114.114.114.114]", gotFallback)
	}
}
