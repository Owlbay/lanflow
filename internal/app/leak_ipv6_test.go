package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/netinfo"
)

// Under TUN the IPv6 routing table tells a bypass from "no IPv6": the
// VM-style LAN (a ULA default route on en0, nothing through the TUN) must
// fail even though the forced-IPv6 request gets no answer.
func TestIPv6LeakRouteJudgements(t *testing.T) {
	noRoute := errors.New("dial tcp6: i/o timeout")
	cases := []struct {
		name    string
		p       ipv6Probe
		want    string
		summary string
	}{
		{"tun, v6 default on en0, tun has no v6 route", ipv6Probe{tun: true, direct6Err: noRoute, routeIface: "en0"}, model.LeakFail, "en0"},
		{"tun owns ::/0, proxy has no v6", ipv6Probe{tun: true, direct6Err: noRoute, routeIface: "en0", routeViaTUN: true}, model.LeakOK, "TUN"},
		{"tun owns ::/0, request left from the node's v6 exit", ipv6Probe{tun: true, direct6: "2606:4700::9", via: "203.0.113.9", routeIface: "en0", routeViaTUN: true, localV6: "2001:db8::1"}, model.LeakOK, "2606:4700::9"},
		{"tun owns ::/0 but the request still left from our address", ipv6Probe{tun: true, direct6: "2001:db8::1", via: "203.0.113.9", routeIface: "en0", routeViaTUN: true, localV6: "2001:db8::1"}, model.LeakFail, "IPv6"},
		{"tun, same exit over v6 and v4", ipv6Probe{tun: true, direct6: "203.0.113.9", via: "203.0.113.9"}, model.LeakOK, "IPv6"},
		{"no tun, no v6 at all", ipv6Probe{sysProxy: true, direct6Err: noRoute}, model.LeakOK, "IPv6"},
		{"tun, no v6 at all (no default route)", ipv6Probe{tun: true, direct6Err: noRoute}, model.LeakOK, "IPv6"},
	}
	for _, c := range cases {
		got := ipv6LeakItem(c.p)
		if got.Status != c.want || !strings.Contains(got.Summary, c.summary) || got.Detail == "" {
			t.Errorf("%s: status %s (want %s) summary %q detail %q", c.name, got.Status, c.want, got.Summary, got.Detail)
		}
		if got.Status == model.LeakFail && !strings.Contains(got.Detail, "inet6-address") {
			t.Errorf("%s: a FAIL must say what to check: %q", c.name, got.Detail)
		}
	}
}

// The service feeds the route reader's answer into the IPv6 item.
func TestLeakCheckUsesIPv6Route(t *testing.T) {
	h := newHarness(t, nil)
	h.s.d.traceURL = "https://trace.invalid/cdn-cgi/trace"
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { return failingClient() }
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return failingClient() }
	h.s.d.appDNS = func(context.Context, string, string, string) ([]string, error) { return []string{"198.18.0.7"}, nil }
	h.s.d.stun = func(context.Context) (string, error) { return "", errors.New("no answer") }
	h.s.d.v6Route = func(context.Context) netinfo.V6Route { return netinfo.V6Route{Interface: "en0"} }
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.s.mu.Lock()
	h.s.state.st.TUN = true
	h.s.mu.Unlock()
	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	if v6 := itemByName(h.s.LeakCheck().Items, "IPv6"); v6.Status != model.LeakFail || !strings.Contains(v6.Summary, "en0") {
		t.Fatalf("IPv6 item = %+v", v6)
	}
	h.s.d.v6Route = func(context.Context) netinfo.V6Route { return netinfo.V6Route{Interface: "en0", ViaTUN: true} }
	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	if v6 := itemByName(h.s.LeakCheck().Items, "IPv6"); v6.Status != model.LeakOK {
		t.Fatalf("IPv6 item with the TUN owning ::/0 = %+v", v6)
	}
}

// An IPv6 address for the name that has IPv4 addresses only comes from a
// DNS64 resolver and holds the NAT64 prefix.
func TestNAT64Text(t *testing.T) {
	notFound := &net.DNSError{Err: "no such host", IsNotFound: true}
	for _, c := range []struct {
		name    string
		answers []string
		err     error
		want    string
	}{
		{"well-known prefix", []string{"64:ff9b::c000:aa", "64:ff9b::c000:ab"}, nil, "有，前缀 64:ff9b::/96"},
		{"/64", []string{"2001:db8:1:2:c0:0:aa00:0"}, nil, "有，前缀 2001:db8:1:2::/64"},
		{"/48", []string{"2001:db8:1:c000:0:ab00::"}, nil, "有，前缀 2001:db8:1::/48"},
		{"/32", []string{"2001:db8:c000:aa::"}, nil, "有，前缀 2001:db8::/32"},
		{"no such record", nil, notFound, "没有发现"},
		{"filtered by package net", nil, &net.AddrError{Err: "no suitable address found", Addr: nat64Host}, "没有发现"},
		{"IPv4 in IPv6 notation", []string{"::ffff:192.0.0.170"}, nil, "没有发现"},
		{"another address", []string{"2001:db8::1"}, nil, "无法判断：系统 DNS 返回了意外的地址"},
		{"no answer", nil, &net.DNSError{Err: "i/o timeout", IsTimeout: true}, "本次没有测到（i/o timeout）"},
	} {
		if got := nat64Text(c.answers, c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The IPv6 item says so, and asks nothing while Lanflow answers the
// system's DNS.
func TestLeakCheckNAT64(t *testing.T) {
	for _, c := range []struct {
		name   string
		tun    bool
		listen string
		want   string
	}{
		{"tun", true, "", "由澜流接管，未判断"},
		{"system DNS is the core", false, "127.0.0.1:1053", "由澜流接管，未判断"},
		{"the network's DNS", false, "", "有，前缀 64:ff9b::/96"},
	} {
		h := newHarness(t, nil)
		h.s.d.httpDirect6 = func(time.Duration) *http.Client { return failingClient() }
		h.s.d.httpVia = func(int, time.Duration) *http.Client { return failingClient() }
		h.s.d.stun = func(context.Context) (string, error) { return "", errors.New("no answer") }
		var asked atomic.Int32
		h.s.d.appDNS = func(_ context.Context, server, name, qtype string) ([]string, error) {
			if name != nat64Host {
				return []string{"198.18.0.7"}, nil
			}
			asked.Add(1)
			if server != "" || qtype != "AAAA" {
				t.Errorf("asked %q for %s", server, qtype)
			}
			return []string{"64:ff9b::c000:aa"}, nil
		}
		if err := h.s.StartCore(); err != nil {
			t.Fatal(err)
		}
		h.s.mu.Lock()
		h.s.state.st.TUN = c.tun
		h.s.state.net.DNS = []string{"127.0.0.1"}
		h.s.state.runtimeDNS = runtimeDNS{Listen: c.listen}
		h.s.mu.Unlock()
		if err := h.s.RunLeakCheck(); err != nil {
			t.Fatal(err)
		}
		rows := itemByName(h.s.LeakCheck().Items, "IPv6").Rows
		if len(rows) != 1 || rows[0].Value != c.want || (asked.Load() > 0) != (c.name == "the network's DNS") {
			t.Errorf("%s: rows %+v, asked %d times", c.name, rows, asked.Load())
		}
	}
}
