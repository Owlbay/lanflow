package app

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/netinfo"
)

var (
	oursV6  = leakPath{tun: true, v4: routeOurs, v6: routeOurs, v6Known: true, v6Iface: "en0"}
	leftV6  = leakPath{tun: true, v4: routeOurs, v6: routePlain, v6Known: true, v6Iface: "en0"}
	plainV6 = leakPath{v4: routePlain, v6: routePlain, v6Known: true, v6Iface: "en0"}
	noneV6  = leakPath{v4: routePlain, v6: routePlain, v6Known: true}
)

// The IPv6 judgement table: the routing table says who takes IPv6, an answer
// proves that there is IPv6, a failure alone proves nothing.
func TestLeakJudgementsIPv6(t *testing.T) {
	timeout := errors.New("dial tcp6: i/o timeout")
	http503 := answeredError{"HTTP 503"}
	noRoute := &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}
	if runtime.GOOS == "windows" {
		noRoute.Err = os.NewSyscallError("connectex", syscall.Errno(10051))
	}
	badCert := &url.Error{Op: "Get", Err: &tls.CertificateVerificationError{Err: errors.New("unknown authority")}}
	addr := netip.MustParseAddr
	own := ownAddrs{public: addr("1.2.3.4"), ifaces: []netip.Addr{addr("2001:db8:1:2::1")}}
	unread := func(p leakPath) leakPath { p.v6, p.v6Known, p.v6Iface = routeUnknown, false, ""; return p }
	other := leakPath{v4: routeOther, v6: routeOther, v6Known: true, v6Iface: "en0", other: "utun5"}
	otherV4 := leakPath{v4: routeOther, v6: routePlain, v6Known: true, v6Iface: "en0", other: "utun5"}
	for _, c := range []struct {
		name    string
		p       ipv6Probe
		want    string
		summary string
		detail  string
	}{
		// Lanflow's TUN is on.
		{"left past the tun, no answer", ipv6Probe{path: leftV6, own: own, err: timeout}, model.LeakWarn, "路由绕过了 TUN（en0）", "inet6-address"},
		{"left past the tun, 503", ipv6Probe{path: leftV6, own: own, err: http503}, model.LeakFail, "路由绕过了 TUN（en0）", "HTTP 503"},
		{"left past the tun from our address", ipv6Probe{path: leftV6, own: own, seen: addr("2001:db8:1:2::1")}, model.LeakFail, "绕过了代理", "2001:db8:1:2::1"},
		{"left past the tun from a temporary address", ipv6Probe{path: leftV6, own: own, seen: addr("2001:db8:1:2:aaaa::9")}, model.LeakFail, "绕过了代理", "2001:db8:1:2:aaaa::9"},
		{"in the tun, not our address", ipv6Probe{path: oursV6, own: own, seen: addr("2606:4700::9")}, model.LeakOK, "经过 Lanflow，出口 2606:4700::9", ""},
		{"in the tun, our address: a rule", ipv6Probe{path: oursV6, own: own, seen: addr("2001:db8:1:2::1")}, model.LeakWarn, "已进入 Lanflow，但按规则直连", leakTestHost},
		{"in the tun, a temporary address of ours: a rule", ipv6Probe{path: oursV6, own: own, seen: addr("2001:db8:1:2:aaaa::9")}, model.LeakWarn, "已进入 Lanflow，但按规则直连", leakTestHost},
		{"in the tun, ours cannot be told behind NAT66", ipv6Probe{path: oursV6, own: ownAddrs{public: addr("1.2.3.4")}, seen: addr("2606:4700::9")}, model.LeakUnknown, "无法确认出口", "NAT"},
		{"in the tun, no answer", ipv6Probe{path: oursV6, own: own, err: timeout}, model.LeakOK, "已由 Lanflow 接管", "i/o timeout"},
		{"in the tun, 503", ipv6Probe{path: oursV6, own: own, err: http503}, model.LeakUnknown, "没有取得出口地址", "HTTP 503"},
		{"in the tun, bad certificate", ipv6Probe{path: oursV6, own: own, err: badCert}, model.LeakUnknown, "没有取得出口地址", ""},
		{"table not read, the node's exit", ipv6Probe{path: unread(oursV6), own: own, seen: addr("2606:4700::9")}, model.LeakUnknown, "无法确认", "路由"},
		{"table not read, our address", ipv6Probe{path: unread(oursV6), own: own, seen: addr("2001:db8:1:2::1")}, model.LeakUnknown, "无法确认", "路由"},
		{"table not read, no answer", ipv6Probe{path: unread(oursV6), own: own, err: timeout}, model.LeakUnknown, "无法确认", "路由"},
		{"tun, no way out over v6", ipv6Probe{path: leakPath{tun: true, v4: routeOurs, v6: routePlain, v6Known: true}, own: own, err: timeout}, model.LeakOK, "没有可用的公网 IPv6", ""},
		// It is off.
		{"no v6 route", ipv6Probe{path: noneV6, sysProxy: true, err: timeout}, model.LeakOK, "没有可用的公网 IPv6", ""},
		{"table not read, the system has no route", ipv6Probe{path: unread(plainV6), err: noRoute}, model.LeakOK, "没有可用的公网 IPv6", ""},
		{"table not read, timeout", ipv6Probe{path: unread(plainV6), err: timeout}, model.LeakUnknown, "无法确认", "i/o timeout"},
		{"table not read, bad certificate", ipv6Probe{path: unread(plainV6), err: badCert}, model.LeakUnknown, "无法确认", ""},
		{"a route, timeout", ipv6Probe{path: plainV6, err: timeout}, model.LeakUnknown, "无法确认", "en0"},
		{"a route, bad certificate", ipv6Probe{path: plainV6, err: badCert}, model.LeakUnknown, "无法确认", "en0"},
		{"a route, 503", ipv6Probe{path: plainV6, sysProxy: true, err: http503}, model.LeakWarn, "可直接访问 IPv6", "TUN"},
		{"table not read, 503", ipv6Probe{path: unread(plainV6), err: http503}, model.LeakUnknown, "无法确认", "能连通"},
		{"our address, system proxy", ipv6Probe{path: plainV6, own: own, sysProxy: true, seen: addr("2001:db8:1:2::1")}, model.LeakWarn, "可直接访问 IPv6（2001:db8:1:2::1）", "不遵守系统代理"},
		{"our address, nothing on", ipv6Probe{path: unread(plainV6), own: own, seen: addr("2001:db8:1:2::1")}, model.LeakWarn, "可直接访问 IPv6", "都未开启"},
		// Another TUN is.
		{"another tun, its exit", ipv6Probe{path: other, own: own, seen: addr("2606:4700::9")}, model.LeakUnknown, "无法确认", "utun5"},
		{"another tun, no answer", ipv6Probe{path: other, own: own, err: timeout}, model.LeakUnknown, "无法确认", "utun5"},
		{"another tun without v6", ipv6Probe{path: otherV4, own: own, seen: addr("2001:db8:1:2::1")}, model.LeakWarn, "可直接访问 IPv6", "没有接管 IPv6"},
	} {
		got := ipv6LeakItem(c.p)
		// Where there is no IPv6 at all the summary says all there is.
		bare := strings.Contains(c.summary, "没有可用的公网 IPv6")
		if got.Status != c.want || !strings.Contains(got.Summary, c.summary) || (got.Detail == "") != bare || !strings.Contains(got.Detail, c.detail) {
			t.Errorf("%s: status %s (want %s) summary %q detail %q", c.name, got.Status, c.want, got.Summary, got.Detail)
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
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	takeTUN(t, h)
	for _, c := range []struct {
		r    netinfo.V6Route
		want string
	}{
		{netinfo.V6Route{Known: true, Interface: "en0"}, model.LeakWarn},
		{netinfo.V6Route{Known: true, Interface: "en0", ViaTUN: true, TUN: h.s.leakRuntime().device}, model.LeakOK},
		{netinfo.V6Route{Known: true, Interface: "en0", ViaTUN: true, TUN: "utun5"}, model.LeakUnknown},
		{netinfo.V6Route{}, model.LeakUnknown},
	} {
		h.s.d.v6Route = func(context.Context) netinfo.V6Route { return c.r }
		if err := h.s.RunLeakCheck(); err != nil {
			t.Fatal(err)
		}
		if v6 := itemByName(h.s.LeakCheck().Items, "IPv6"); v6.Status != c.want {
			t.Errorf("%+v: %+v, want %s", c.r, v6, c.want)
		}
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
		{"tun", true, "", "由 Lanflow 接管，未判断"},
		{"system DNS is the core", false, "127.0.0.1:53", "由 Lanflow 接管，未判断"},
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
