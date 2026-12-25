package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/sysdns"
)

// traceServer answers like Cloudflare's /cdn-cgi/trace for the given ip.
func traceServer(t *testing.T, ip string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("fl=1\nip=" + ip + "\nloc=HK\ncolo=HKG\n"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// rewriteRT sends every request to target instead of the URL's host, so a
// client stands for one network path (direct over IPv6, via the proxy).
type rewriteRT struct{ target string }

func (r rewriteRT) RoundTrip(req *http.Request) (*http.Response, error) {
	u, err := url.Parse(r.target)
	if err != nil {
		return nil, err
	}
	req2 := req.Clone(req.Context())
	req2.URL.Scheme, req2.URL.Host, req2.Host = u.Scheme, u.Host, u.Host
	return http.DefaultTransport.RoundTrip(req2)
}

func clientTo(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: rewriteRT{target: srv.URL}}
}

func failingClient() *http.Client {
	return &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial tcp6: no route to host")
	})}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func itemByName(items []model.LeakItem, name string) model.LeakItem {
	for _, it := range items {
		if it.Name == name {
			return it
		}
	}
	return model.LeakItem{}
}

// takeTUN turns Lanflow's TUN on, as far as the leak check can see: it has
// the default routes, and the system's DNS servers are reached through it.
func takeTUN(t *testing.T, h *harness) {
	t.Helper()
	dev := h.s.leakRuntime().device
	stubIfaces(t, dev)
	h.s.d.routeTo = func(context.Context, netip.Addr) (netinfo.Route, error) {
		return netinfo.Route{Interface: dev, TUN: true}, nil
	}
	h.s.mu.Lock()
	h.s.state.st.TUN = true
	h.s.mu.Unlock()
}

// stubIfaces makes names the interfaces the system has.
func stubIfaces(t *testing.T, names ...string) {
	t.Helper()
	old := ifaceExists
	ifaceExists = func(name string) bool { return slices.Contains(names, name) }
	t.Cleanup(func() { ifaceExists = old })
}

// The leak check needs the running core, runs both probes and publishes
// the result; with TUN on, Fake-IP answers from the system resolver and
// an IPv6 request that leaves through the proxy exit both pass.
func TestLeakCheckTUNAllClear(t *testing.T) {
	exit := traceServer(t, "2606:4700::1")
	h := newHarness(t, nil)
	h.s.d.traceURL = "https://trace.invalid/cdn-cgi/trace"
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { return clientTo(exit) }
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return clientTo(exit) }
	h.s.d.appDNS = func(_ context.Context, server, name, qtype string) ([]string, error) {
		switch server {
		case "":
			return []string{"198.18.0.7"}, nil
		case leakPublicDNS:
			return []string{"104.16.124.96"}, nil
		}
		t.Errorf("unexpected resolver %q", server)
		return nil, errors.New("unexpected")
	}
	h.s.d.physicalDNS = func(ctx context.Context, server, name string) ([]string, error) {
		return h.s.d.appDNS(ctx, server, name, "A")
	}
	h.s.d.stun = func(context.Context) (string, error) { return "", netx.ErrSTUNUnreachable }
	h.s.d.stun6 = func(context.Context) (string, error) { return "2606:4700::1", nil }
	if err := h.s.RunLeakCheck(); err == nil {
		t.Fatal("leak check must need the running core")
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { return h.s.You() != nil }) {
		t.Fatal("You() not fetched")
	}
	takeTUN(t, h)
	h.s.d.v6Route = func(context.Context) netinfo.V6Route {
		return netinfo.V6Route{Known: true, ViaTUN: true, TUN: h.s.leakRuntime().device}
	}
	h.s.mu.Lock()
	h.s.state.net.DNS = []string{"223.5.5.5"}
	h.s.state.runtimeDNS = parseRuntimeDNS([]byte("dns:\n  enhanced-mode: fake-ip\n  fake-ip-range: 198.18.0.1/16\n"))
	h.s.mu.Unlock()

	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	lk := h.s.LeakCheck()
	if lk.Checking || lk.CheckedAt.IsZero() || len(lk.Items) != 5 {
		t.Fatalf("result = %+v", lk)
	}
	if dns := itemByName(lk.Items, "DNS"); dns.Status != model.LeakOK || !strings.Contains(dns.Detail, "Fake-IP") {
		t.Fatalf("DNS item = %+v", dns)
	}
	if v6 := itemByName(lk.Items, "IPv6"); v6.Status != model.LeakOK || !strings.Contains(v6.Summary, "2606:4700::1") {
		t.Fatalf("IPv6 item = %+v", v6)
	}
	// The STUN-mapped address is the proxied exit: UDP goes through TUN.
	if rtc := itemByName(lk.Items, model.LeakItemWebRTC); rtc.Status != model.LeakOK || !strings.Contains(rtc.Summary, "2606:4700::1") || len(rtc.Rows) != 3 {
		t.Fatalf("WebRTC item = %+v", rtc)
	}
	// Fake-IP answers come from the core: nothing to compare, all clear.
	if cmp := itemByName(lk.Items, model.LeakItemDNSCmp); cmp.Status != model.LeakOK || len(cmp.Rows) != 3 || cmp.Rows[2].Value != "104.16.124.96" || cmp.Title == "" {
		t.Fatalf("DNS 对比 item = %+v", cmp)
	}
	// IP 类型 is informational: exit and (when known) the real endpoint.
	if typ := itemByName(lk.Items, model.LeakItemIPType); typ.Status != model.LeakOK || !strings.Contains(typ.Summary, "2606:4700::1") || len(typ.Rows) != 2 {
		t.Fatalf("IP 类型 item = %+v", typ)
	}
}

// With TUN on, real addresses from the system resolver in fake-ip mode
// and an IPv6 request that leaves from the machine's own address are
// both reported as leaks, with the reason and what to do.
func TestLeakCheckTUNLeaks(t *testing.T) {
	own := traceServer(t, "2001:db8::10")
	exit := traceServer(t, "2606:4700::1")
	h := newHarness(t, nil)
	h.s.d.traceURL = "https://trace.invalid/cdn-cgi/trace"
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { return clientTo(own) }
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return clientTo(exit) }
	h.s.d.appDNS = func(_ context.Context, server, name, _ string) ([]string, error) {
		if name == "example.com" {
			return []string{"93.184.215.14"}, nil
		}
		if server == leakPublicDNS {
			return []string{"104.16.124.96"}, nil // the public resolver disagrees with the system one
		}
		return []string{"104.16.123.96"}, nil
	}
	h.s.d.stun = func(context.Context) (string, error) { return "1.2.3.4", nil } // fakeLoc.Direct's address
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { return h.s.You() != nil }) {
		t.Fatal("You() not fetched")
	}
	takeTUN(t, h)
	h.s.d.v6Route = func(context.Context) netinfo.V6Route { return netinfo.V6Route{Known: true, Interface: "en0"} }
	h.s.d.localAddrs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("2001:db8::1")} }
	h.s.d.physicalDNS = func(ctx context.Context, server, name string) ([]string, error) {
		return h.s.d.appDNS(ctx, server, name, "A")
	}
	h.ctrl.mu.Lock()
	h.ctrl.dnsAnswers = []string{"104.16.132.229"}
	h.ctrl.mu.Unlock()
	h.s.mu.Lock()
	h.s.state.net.DNS = []string{"192.168.1.1"}
	h.s.state.runtimeDNS = parseRuntimeDNS([]byte("dns:\n  enhanced-mode: fake-ip\n"))
	h.s.mu.Unlock()
	if err := h.s.RunLeakCheckWith("https://Example.com/path"); err != nil {
		t.Fatal(err)
	}
	lk := h.s.LeakCheck()
	dns := itemByName(lk.Items, "DNS")
	wantHint := "自动设置系统 DNS"
	if !sysdns.Supported() {
		wantHint = "系统网络设置"
	}
	if dns.Status != model.LeakFail || !strings.Contains(dns.Detail, "192.168.1.1") || !strings.Contains(dns.Detail, wantHint) {
		t.Fatalf("DNS item = %+v", dns)
	}
	v6 := itemByName(lk.Items, "IPv6")
	if v6.Status != model.LeakFail || !strings.Contains(v6.Detail, "2001:db8::10") {
		t.Fatalf("IPv6 item = %+v", v6)
	}
	// UDP left from the real address although TUN is on.
	rtc := itemByName(lk.Items, model.LeakItemWebRTC)
	if rtc.Status != model.LeakFail || !strings.Contains(rtc.Summary, "1.2.3.4") || !strings.Contains(rtc.Detail, "udp: false") {
		t.Fatalf("WebRTC item = %+v", rtc)
	}
	// The test host's system answer matches neither the core nor the public
	// resolver: flagged; the user's domain, cleaned to its host, agrees with
	// the public one and is listed too.
	cmp := itemByName(lk.Items, model.LeakItemDNSCmp)
	if cmp.Status != model.LeakWarn || !strings.Contains(cmp.Summary, leakTestHost) || strings.Contains(cmp.Summary, "example.com") || len(cmp.Rows) != 6 {
		t.Fatalf("DNS 对比 item = %+v", cmp)
	}
	if !strings.HasPrefix(cmp.Rows[4].Value, "example.com：93.184.215.14") || !strings.Contains(cmp.Rows[1].Value, "104.16.123.96") {
		t.Fatalf("DNS 对比 rows = %+v", cmp.Rows)
	}
}

// System-proxy mode without TUN: only apps honoring the proxy are
// covered, so both items are partial; no IPv6 route means nothing to leak.
func TestLeakCheckSystemProxyPartial(t *testing.T) {
	h := newHarness(t, nil)
	h.s.d.traceURL = "https://trace.invalid/cdn-cgi/trace"
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { return failingClient() }
	exit := traceServer(t, "203.0.113.9")
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return clientTo(exit) }
	h.s.d.appDNS = func(context.Context, string, string, string) ([]string, error) {
		return []string{"104.16.123.96"}, nil
	}
	h.s.d.stun = func(context.Context) (string, error) { return "", netx.ErrSTUNUnreachable }
	h.s.d.v6Route = func(context.Context) netinfo.V6Route { return netinfo.V6Route{Known: true} }
	if err := h.s.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	h.s.mu.Lock()
	h.s.state.net.DNS = []string{"192.168.1.1"}
	h.s.mu.Unlock()
	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	lk := h.s.LeakCheck()
	if dns := itemByName(lk.Items, "DNS"); dns.Status != model.LeakWarn || !strings.Contains(dns.Detail, "TUN") {
		t.Fatalf("DNS item = %+v", dns)
	}
	if v6 := itemByName(lk.Items, "IPv6"); v6.Status != model.LeakOK {
		t.Fatalf("IPv6 item = %+v", v6)
	}
	// No STUN answer: nothing was measured, so it is not called fine.
	if rtc := itemByName(lk.Items, model.LeakItemWebRTC); rtc.Status != model.LeakUnknown || !strings.Contains(rtc.Summary, "STUN") {
		t.Fatalf("WebRTC item = %+v", rtc)
	}
	// The exit came from the proxied trace; the fake locator knows no ASN.
	if typ := itemByName(lk.Items, model.LeakItemIPType); typ.Status != model.LeakOK || !strings.Contains(typ.Summary, "203.0.113.9") || !strings.Contains(typ.Summary, "类型未知") {
		t.Fatalf("IP 类型 item = %+v", typ)
	}

	// Direct mode: nothing to check.
	if err := h.s.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	if items := h.s.LeakCheck().Items; len(items) != 5 {
		t.Fatalf("direct mode items = %d", len(items))
	}
	for _, it := range h.s.LeakCheck().Items {
		if it.Status != model.LeakSkipped {
			t.Fatalf("direct mode item = %+v", it)
		}
	}
}

// The WebRTC judgement table.
func TestLeakJudgementsWebRTC(t *testing.T) {
	addr := netip.MustParseAddr
	addrs := func(in ...string) (out []netip.Addr) {
		for _, a := range in {
			out = append(out, addr(a))
		}
		return out
	}
	own := ownAddrs{public: addr("1.2.3.4"), ifaces: addrs("2001:db8:1:2::1")}
	exit := leakExit{addrs: addrs("203.0.113.9")}
	old := leakExit{err: errors.New("timeout"), old: addr("203.0.113.9")}
	other := leakPath{v4: routeOther, v6: routeOther, other: "utun5"}
	both := oursV6
	both.v4, both.other = routeOther, "utun5"
	unsure := oursV6
	unsure.v4 = routeUnknown
	const ok, warn, fail, unknown = model.LeakOK, model.LeakWarn, model.LeakFail, model.LeakUnknown
	for _, c := range []struct {
		name    string
		p       webrtcProbe
		want    string
		summary string
		detail  string
	}{
		{"udp blocked", webrtcProbe{path: plainV6, own: own, exit: exit, err: errors.New("timeout")}, unknown, "没有得到响应", ""},
		{"through the tun", webrtcProbe{path: oursV6, own: own, exit: exit, seen: addrs("203.0.113.9")}, ok, "经过 Lanflow，出口 203.0.113.9", ""},
		{"real ip under tun", webrtcProbe{path: oursV6, own: own, exit: exit, seen: addrs("1.2.3.4")}, fail, "1.2.3.4", "TUN"},
		{"real ip under system proxy", webrtcProbe{path: plainV6, own: own, exit: exit, seen: addrs("1.2.3.4")}, warn, "1.2.3.4", "开启 TUN"},
		{"the test host goes direct by a rule, tun", webrtcProbe{path: oursV6, own: own, exit: leakExit{addrs: addrs("1.2.3.4")}, seen: addrs("1.2.3.4")}, fail, "暴露了真实 IP", ""},
		{"the test host goes direct by a rule, no tun", webrtcProbe{path: plainV6, own: own, exit: leakExit{addrs: addrs("1.2.3.4")}, seen: addrs("1.2.3.4")}, warn, "暴露真实 IP", ""},
		{"like the exit, our address unknown", webrtcProbe{path: oursV6, exit: exit, seen: addrs("203.0.113.9")}, unknown, "不知道本机公网地址", "按规则直连"},
		{"another tun, the same node", webrtcProbe{path: other, own: own, exit: exit, seen: addrs("203.0.113.9")}, unknown, "不是 Lanflow 接管的", "utun5"},
		{"another tun over ours, the same node", webrtcProbe{path: both, own: own, exit: exit, seen: addrs("203.0.113.9")}, unknown, "不是 Lanflow 接管的", "utun5"},
		{"another tun, the real ip", webrtcProbe{path: other, own: own, exit: exit, seen: addrs("1.2.3.4")}, warn, "暴露真实 IP", "utun5"},
		{"no tun, a router with the same node", webrtcProbe{path: plainV6, own: own, exit: exit, seen: addrs("203.0.113.9")}, warn, "不是 Lanflow 接管的", "路由器"},
		{"the default route is not known", webrtcProbe{path: unsure, own: own, exit: exit, seen: addrs("203.0.113.9")}, unknown, "无法确认由 Lanflow 接管", ""},
		{"some third address", webrtcProbe{path: oursV6, own: own, exit: exit, seen: addrs("9.9.9.9")}, unknown, "不是代理出口", ""},
		{"nothing to compare with", webrtcProbe{path: plainV6, seen: addrs("9.9.9.9")}, unknown, "没有取得代理出口", ""},
		{"own ipv6", webrtcProbe{path: plainV6, own: own, exit: exit, seen: addrs("2001:db8:1:2::1")}, warn, "暴露真实 IP", ""},
		{"a temporary ipv6 address of the same /64", webrtcProbe{path: plainV6, own: own, exit: exit, seen: addrs("2001:db8:1:2:aaaa::9")}, warn, "暴露真实 IP", ""},
		{"ipv6 against an ipv4 exit", webrtcProbe{path: oursV6, own: own, exit: exit, seen: addrs("2606:4700::9")}, unknown, "地址类型不同", "2606:4700::9"},
		{"ipv4 against an ipv6 exit", webrtcProbe{path: oursV6, own: own, exit: leakExit{addrs: addrs("2606:4700::9")}, seen: addrs("203.0.113.9")}, unknown, "地址类型不同", "203.0.113.9"},
		{"each family against its own", webrtcProbe{path: oursV6, own: own, exit: leakExit{addrs: addrs("2606:4700::9", "203.0.113.9")}, seen: addrs("203.0.113.9", "2606:4700::9")}, ok, "经过 Lanflow", ""},
		{"the worse family counts", webrtcProbe{path: oursV6, own: own, exit: exit, seen: addrs("203.0.113.9", "2001:db8:1:2::1")}, fail, "2001:db8:1:2::1", ""},
		{"like the exit of before", webrtcProbe{path: oursV6, own: own, exit: old, seen: addrs("203.0.113.9")}, ok, "上次测得的代理出口一致", "本次没有取得"},
		{"like the exit of before, our address unknown", webrtcProbe{path: oursV6, exit: old, seen: addrs("203.0.113.9")}, unknown, "不知道本机公网地址", ""},
		{"like the exit of before, our address too", webrtcProbe{path: oursV6, own: ownAddrs{public: addr("203.0.113.9")}, exit: old, seen: addrs("203.0.113.9")}, fail, "暴露了真实 IP", ""},
		{"unlike the exit of before", webrtcProbe{path: oursV6, own: own, exit: old, seen: addrs("9.9.9.9")}, unknown, "没有取得代理出口", ""},
	} {
		got := webrtcLeakItem(c.p)
		if got.Status != c.want || !strings.Contains(got.Summary, c.summary) || got.Detail == "" || !strings.Contains(got.Detail, c.detail) || len(got.Rows) != 3 {
			t.Errorf("%s: want %s, got %+v", c.name, c.want, got)
		}
		if c.p.exit.old.IsValid() && !strings.Contains(got.Rows[1].Value, "上次测得 203.0.113.9") {
			t.Errorf("%s: the exit's row must say it is an old one: %q", c.name, got.Rows[1].Value)
		}
	}
}

// The DNS comparison judgement table.
func TestLeakJudgementsDNSCompare(t *testing.T) {
	a := func(name string, core, sys, pub []string, direct bool) dnsAnswers {
		return dnsAnswers{name: name, core: core, sys: sys, pub: pub, pubDirect: direct}
	}
	one, two, nine := []string{"1.1.1.1"}, []string{"2.2.2.2"}, []string{"9.9.9.9"}
	fakeIP := []string{"198.18.0.5"}
	off := dnsProbe{path: plainV6}
	real := dnsProbe{path: oursV6, intoTUN: true}
	fake := dnsProbe{path: oursV6, intoTUN: true, fakeIP: true, sysAnswers: fakeIP}
	foreign := dnsProbe{path: plainV6, fakeIP: true, sysAnswers: fakeIP}
	agree := a("a.example", one, one, two, true)
	hijack := a("c.example", one, nine, two, true)
	cases := []struct {
		name    string
		p       dnsCompareProbe
		want    string
		summary string
	}{
		{"agrees with core", dnsCompareProbe{off, []dnsAnswers{agree}}, model.LeakOK, "一致"},
		{"agrees with public", dnsCompareProbe{off, []dnsAnswers{a("b.example", one, two, two, true)}}, model.LeakOK, "一致"},
		{"hijacked", dnsCompareProbe{off, []dnsAnswers{agree, hijack}}, model.LeakWarn, "c.example"},
		{"our fake-ip", dnsCompareProbe{fake, []dnsAnswers{a("d.example", one, fakeIP, two, true)}}, model.LeakOK, "由 Lanflow 解析，无需对比"},
		{"another's fake-ip", dnsCompareProbe{foreign, []dnsAnswers{a("d.example", one, fakeIP, two, true)}}, model.LeakUnknown, "Fake-IP"},
		{"another's fake-ip, nothing else answered", dnsCompareProbe{foreign, []dnsAnswers{a("d.example", nil, fakeIP, nil, true)}}, model.LeakUnknown, "Fake-IP"},
		{"system dns is the core listener", dnsCompareProbe{dnsProbe{path: plainV6, listen: "127.0.0.1:53", sysDNS: []string{"127.0.0.1"}}, []dnsAnswers{hijack}}, model.LeakOK, "由 Lanflow 解析"},
		{"public resolver timed out but system agrees with core", dnsCompareProbe{off, []dnsAnswers{a("e.example", one, one, nil, true)}}, model.LeakOK, "一致"},
		{"nothing resolved", dnsCompareProbe{off, []dnsAnswers{{name: "f.example", sysErr: errors.New("timeout")}}}, model.LeakUnknown, "f.example"},
		{"only the system answered", dnsCompareProbe{off, []dnsAnswers{a("g.example", nil, one, nil, true)}}, model.LeakUnknown, "g.example"},
		{"tun: like the core only, which may have answered", dnsCompareProbe{real, []dnsAnswers{agree}}, model.LeakUnknown, "独立"},
		{"tun: like the public one asked past it", dnsCompareProbe{real, []dnsAnswers{a("h.example", one, one, one, true)}}, model.LeakOK, "一致"},
		{"tun: the public query was taken too", dnsCompareProbe{real, []dnsAnswers{a("h.example", one, one, one, false)}}, model.LeakUnknown, "独立"},
		{"tun: unlike a public query that was taken", dnsCompareProbe{real, []dnsAnswers{a("h.example", one, nine, two, false)}}, model.LeakUnknown, "独立"},
	}
	for _, c := range cases {
		got := dnsCompareItem(c.p)
		if got.Status != c.want || !strings.Contains(got.Summary, c.summary) || len(got.Rows) != 3*len(c.p.names) {
			t.Errorf("%s: want %s, got %+v", c.name, c.want, got)
		}
		// Only agreeing answers may go without a word, and only when the
		// core and the public resolver gave the same.
		differ := false
		for _, n := range c.p.names {
			differ = differ || len(n.core) > 0 && len(n.pub) > 0 && !overlaps(n.core, n.pub)
		}
		if wantDetail := c.want != model.LeakOK || c.summary == "一致" && differ; (got.Detail != "") != wantDetail {
			t.Errorf("%s: want a detail %v, got %q", c.name, wantDetail, got.Detail)
		}
		if strings.Contains(got.Detail, "相互印证") {
			t.Errorf("%s: %q", c.name, got.Detail)
		}
		if marked := strings.Contains(got.Rows[2].Value, "不作独立对比"); marked != (len(c.p.names[0].pub) > 0 && !c.p.names[0].pubDirect) {
			t.Errorf("%s: public row %q", c.name, got.Rows[2].Value)
		}
	}
	if got := dnsCompareItem(cases[2].p); strings.Contains(got.Summary, "a.example") {
		t.Errorf("only the hijacked name is named: %q", got.Summary)
	}
	timeout := dnsCompareProbe{off, []dnsAnswers{{name: "e.example", core: one, sys: one, pubErr: errors.New("i/o timeout")}}}
	if got := dnsCompareItem(timeout); !strings.Contains(got.Rows[2].Value, "timeout") {
		t.Errorf("failed lookups show the reason: %+v", got.Rows)
	}
}

// The advice to turn TUN on is only given while it is off, and the agreeing
// answers need a word only when the core and the public resolver differ.
func TestLeakDNSCompareAdvice(t *testing.T) {
	one, two, nine := []string{"1.1.1.1"}, []string{"2.2.2.2"}, []string{"9.9.9.9"}
	hijack := []dnsAnswers{{name: "c.example", core: one, sys: nine, pub: two, pubDirect: true}}
	for _, tun := range []bool{false, true} {
		path := plainV6
		if tun {
			path = oursV6
		}
		got := dnsCompareItem(dnsCompareProbe{dnsProbe{path: path, intoTUN: tun}, hijack})
		if got.Status != model.LeakWarn || strings.Contains(got.Detail, "开启 TUN") == tun {
			t.Errorf("tun %v: %+v", tun, got)
		}
		if sysdns.Supported() && !strings.Contains(got.Detail, "自动设置系统 DNS") {
			t.Errorf("tun %v: no system DNS advice: %q", tun, got.Detail)
		}
	}
	for pub, differ := range map[string]bool{"1.1.1.1": false, "2.2.2.2": true} {
		got := dnsCompareItem(dnsCompareProbe{dnsProbe{path: plainV6}, []dnsAnswers{{name: "a.example", core: one, sys: one, pub: []string{pub}, pubDirect: true}}})
		if got.Status != model.LeakOK || (got.Detail != "") != differ {
			t.Errorf("public %s: %+v", pub, got)
		}
	}
}

// IP 类型 words the exit's kind and lists both endpoints.
func TestIPTypeItem(t *testing.T) {
	dc := ipTypeItem(ipTypeProbe{exit: model.EndpointInfo{IP: "45.76.211.38", ASN: "AS20473", ISP: "Vultr"}, direct: model.EndpointInfo{IP: "116.227.38.12", ASN: "AS4812", ISP: "中国电信"}})
	if dc.Status != model.LeakOK || dc.Summary != "出口 45.76.211.38 · AS20473 Vultr · 机房 IP" || !strings.Contains(dc.Detail, "机房") || len(dc.Rows) != 2 || !strings.Contains(dc.Rows[1].Value, "运营商网络") {
		t.Fatalf("datacenter exit = %+v", dc)
	}
	home := ipTypeItem(ipTypeProbe{exit: model.EndpointInfo{IP: "1.2.3.4", ASN: "AS7922", ISP: "Comcast"}})
	if home.Status != model.LeakOK || !strings.Contains(home.Detail, "运营商网络") || !strings.Contains(home.Summary, "运营商网络") || home.Rows[1].Value != "—" {
		t.Fatalf("residential exit = %+v", home)
	}
	none := ipTypeItem(ipTypeProbe{exitErr: errors.New("Get \"https://x\": dial tcp: connection refused")})
	if none.Status != model.LeakUnknown || !strings.Contains(none.Detail, "connection refused") {
		t.Fatalf("no exit = %+v", none)
	}
	// The exit of before is only shown, and an HTTP error is not the node's.
	old := ipTypeItem(ipTypeProbe{exitErr: answeredError{"HTTP 503"}, old: model.EndpointInfo{IP: "1.2.3.4"}})
	if old.Status != model.LeakUnknown || !strings.Contains(old.Rows[0].Value, "上次测得 1.2.3.4") || !strings.Contains(old.Detail, "HTTP 503") || strings.Contains(old.Detail, "节点") {
		t.Fatalf("exit of before = %+v", old)
	}
}

// leakDomain accepts a host or URL and rejects what cannot be a domain.
func TestLeakDomain(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "  ": "", "Example.COM": "example.com", "https://Example.com/path?q=1": "example.com", "example.com:443": "example.com",
		"example.com.": "example.com", "localhost": "", "1.2.3.4": "", leakTestHost: "", "a b.com": "", "sub.example.co.uk/": "sub.example.co.uk",
	} {
		if got := leakDomain(in); got != want {
			t.Errorf("leakDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

// The DNS judgement table: what each observation means.
func TestLeakJudgementsDNS(t *testing.T) {
	fake := []string{"198.18.0.9"}
	one := []string{"1.2.3.4"}
	other := leakPath{v4: routeOther, other: "utun5"}
	both := oursV6
	both.v4, both.other = routeOther, "utun5"
	cases := []struct {
		name    string
		p       dnsProbe
		want    string
		summary string
	}{
		{"system DNS points at the listener", dnsProbe{path: oursV6, listen: "127.0.0.1:53", sysDNS: []string{"127.0.0.1"}, sysAnswers: one}, model.LeakOK, "指向 Lanflow"},
		{"something else is on port 53", dnsProbe{path: plainV6, sysProxy: true, listen: "127.0.0.1:1053", sysDNS: []string{"127.0.0.1"}, sysAnswers: one}, model.LeakWarn, "系统代理"},
		{"real-ip answers agree", dnsProbe{path: oursV6, intoTUN: true, sysAnswers: []string{"1.2.3.4", "5.6.7.8"}, coreAnswers: []string{"5.6.7.8"}}, model.LeakUnknown, "无法确认"},
		{"real-ip answers differ", dnsProbe{path: oursV6, intoTUN: true, sysAnswers: one, coreAnswers: []string{"5.6.7.8"}}, model.LeakUnknown, "无法确认"},
		{"resolver failed", dnsProbe{path: oursV6, sysErr: errors.New("timeout")}, model.LeakUnknown, "无法解析"},
		{"nothing on", dnsProbe{path: plainV6, sysAnswers: one}, model.LeakWarn, "都未开启"},
		{"fake-ip, DNS servers inside the tun", dnsProbe{path: oursV6, intoTUN: true, fakeIP: true, sysAnswers: fake}, model.LeakOK, "经过 Lanflow"},
		{"fake-ip, the listener gives the same", dnsProbe{path: oursV6, fakeIP: true, sysAnswers: fake, listenAnswers: fake}, model.LeakOK, "经过 Lanflow"},
		{"fake-ip, the listener gives another", dnsProbe{path: oursV6, intoTUN: true, fakeIP: true, sysAnswers: fake, listenAnswers: []string{"198.18.0.44"}}, model.LeakUnknown, "无法确认"},
		{"fake-ip of a router on the local network", dnsProbe{path: oursV6, fakeIP: true, sysAnswers: fake}, model.LeakUnknown, "无法确认"},
		{"fake-ip while ours are real addresses", dnsProbe{path: oursV6, intoTUN: true, sysAnswers: fake}, model.LeakUnknown, "无法确认"},
		{"fake-ip, no tun", dnsProbe{path: plainV6, sysProxy: true, fakeIP: true, sysDNS: []string{"114.114.114.114"}, sysAnswers: fake}, model.LeakWarn, "不是 Lanflow 分配的"},
		{"fake-ip of another tun", dnsProbe{path: other, fakeIP: true, sysAnswers: fake}, model.LeakUnknown, "无法确认"},
		{"fake-ip, another tun over ours", dnsProbe{path: both, intoTUN: true, fakeIP: true, sysAnswers: fake}, model.LeakUnknown, "无法确认"},
		{"real addresses in fake-ip mode", dnsProbe{path: oursV6, fakeIP: true, sysAnswers: one}, model.LeakFail, "未经过 Lanflow"},
		{"the core gives a real address for the name too", dnsProbe{path: oursV6, fakeIP: true, sysAnswers: one, listenAnswers: one}, model.LeakUnknown, "无法确认"},
	}
	for _, c := range cases {
		if got := dnsLeakItem(c.p); got.Status != c.want || !strings.Contains(got.Summary, c.summary) || (got.Detail == "") != c.p.viaListener() {
			t.Errorf("%s: want %s, got %+v", c.name, c.want, got)
		}
	}
}

// fetchTraceIP reads the ip= line and rejects other answers.
func TestFetchTraceIP(t *testing.T) {
	ok := traceServer(t, "203.0.113.9")
	ip, err := fetchTraceIP(context.Background(), ok.Client(), ok.URL)
	if err != nil || ip.String() != "203.0.113.9" {
		t.Fatalf("ip = %q, %v", ip, err)
	}
	bad := traceServer(t, "")
	if _, err := fetchTraceIP(context.Background(), bad.Client(), bad.URL); !gotAnswer(err) || !strings.Contains(err.Error(), "503") {
		t.Fatal("HTTP 503 is an answer without an address")
	}
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("fl=1\n")) }))
	defer empty.Close()
	if _, err := fetchTraceIP(context.Background(), empty.Client(), empty.URL); err == nil {
		t.Fatal("missing ip= must fail")
	}
}
