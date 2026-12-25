package app

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/netinfo"
)

// Whose the default route is.
func TestLeakJudgementsPath(t *testing.T) {
	h := newHarness(t, nil)
	rt := leakRuntime{read: true, device: "utun1700"}
	stubIfaces(t, "utun1700", "utun5")
	to := func(ifaces ...string) func(context.Context, netip.Addr) (netinfo.Route, error) {
		return func(_ context.Context, a netip.Addr) (netinfo.Route, error) {
			name := ifaces[0]
			if a == routeSamples[1] && len(ifaces) > 1 {
				name = ifaces[1]
			}
			return netinfo.Route{Interface: name, TUN: strings.HasPrefix(name, "utun")}, nil
		}
	}
	failing := func(context.Context, netip.Addr) (netinfo.Route, error) {
		return netinfo.Route{}, errors.New("no route")
	}
	for _, c := range []struct {
		name    string
		tun     bool
		routeTo func(context.Context, netip.Addr) (netinfo.Route, error)
		hint    string // what otherTUN finds
		device  string
		want    routeOwner
		other   string
	}{
		{"ours", true, to("utun1700"), "", "utun1700", routeOurs, ""},
		{"another over ours", true, to("utun5"), "", "utun1700", routeOther, "utun5"},
		{"tun on, no route into it", true, to("en0"), "", "utun1700", routePlain, ""},
		{"half of it", true, to("utun1700", "en0"), "", "utun1700", routeUnknown, ""},
		{"cannot be read", true, failing, "", "utun1700", routeUnknown, ""},
		{"no reader", true, nil, "", "utun1700", routeUnknown, ""},
		{"the core picked the name", true, to("utun5"), "", "", routeUnknown, ""},
		{"the core took another name", true, to("utun5"), "", "utun1800", routeUnknown, ""},
		{"no tun", false, to("en0"), "", "utun1700", routePlain, ""},
		{"no tun of ours", false, to("utun5"), "", "utun1700", routeOther, "utun5"},
		{"no tun, found in the table only", false, failing, "utun5", "utun1700", routeOther, "utun5"},
	} {
		h.s.d.routeTo, h.tunOf, rt.device = c.routeTo, c.hint, c.device
		p := h.s.leakPath(context.Background(), c.tun, rt)
		if p.v4 != c.want || p.other != c.other || (p.otherTUNNotice() != "") != (c.other != "") || !strings.Contains(p.otherTUNNotice(), c.other) {
			t.Errorf("%s: %+v, want %v %q", c.name, p, c.want, c.other)
		}
	}

	// The system's DNS servers: one on the local network is not in the TUN.
	h.s.d.routeTo = func(_ context.Context, a netip.Addr) (netinfo.Route, error) {
		if a.IsPrivate() {
			return netinfo.Route{Interface: "en0"}, nil
		}
		return netinfo.Route{Interface: "utun1700", TUN: true}, nil
	}
	rt.device = "utun1700"
	for want, servers := range map[bool][]string{true: {"223.5.5.5", "119.29.29.29"}, false: {"223.5.5.5", "192.168.1.1"}} {
		if got := h.s.dnsIntoTUN(context.Background(), leakPath{tun: true}, rt, servers); got != want {
			t.Errorf("dnsIntoTUN(%v) = %v", servers, got)
		}
	}
	if h.s.dnsIntoTUN(context.Background(), leakPath{tun: true}, rt, nil) {
		t.Error("no known DNS server is no evidence")
	}
}

// leakHarness is a running service whose leak check measures: the exit
// 203.0.113.9, this machine 1.2.3.4 and STUN what stun returns.
func leakHarness(t *testing.T, stun string) *harness {
	t.Helper()
	exit := traceServer(t, "203.0.113.9")
	h := newHarness(t, nil)
	h.s.d.traceURL = "https://trace.invalid/cdn-cgi/trace"
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { return failingClient() }
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return clientTo(exit) }
	h.s.d.appDNS = func(context.Context, string, string, string) ([]string, error) { return []string{"198.18.0.7"}, nil }
	h.s.d.stun = func(context.Context) (string, error) { return stun, nil }
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { return h.s.You() != nil }) {
		t.Fatal("You() not fetched")
	}
	return h
}

func runLeak(t *testing.T, h *harness) model.LeakResult {
	t.Helper()
	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	return h.s.LeakCheck()
}

// With another program's TUN on the same node nothing is called fine, and
// the result says who takes the traffic.
func TestLeakCheckOtherTUN(t *testing.T) {
	h := leakHarness(t, "203.0.113.9")
	h.s.d.routeTo = func(context.Context, netip.Addr) (netinfo.Route, error) {
		return netinfo.Route{Interface: "utun5", TUN: true}, nil
	}
	h.s.d.v6Route = func(context.Context) netinfo.V6Route { return netinfo.V6Route{Known: true, ViaTUN: true, TUN: "utun5"} }
	lk := runLeak(t, h)
	if !strings.Contains(lk.Notice, "另一个 TUN（utun5）正在接管本机流量") || !strings.Contains(lk.Notice, "先关闭那个软件的 TUN 再检测") {
		t.Errorf("notice = %q", lk.Notice)
	}
	for _, it := range lk.Items {
		if it.Name != model.LeakItemIPType && it.Status != model.LeakUnknown {
			t.Errorf("%s = %+v", it.Name, it)
		}
	}
	if v := itemByName(lk.Items, "IPv6").Rows[0].Value; v != "由另一个 TUN 接管，未判断" {
		t.Errorf("NAT64 = %q", v)
	}
	h.s.d.routeTo = func(context.Context, netip.Addr) (netinfo.Route, error) { return netinfo.Route{Interface: "en0"}, nil }
	h.s.d.v6Route = func(context.Context) netinfo.V6Route { return netinfo.V6Route{Known: true} }
	if lk = runLeak(t, h); lk.Notice != "" {
		t.Errorf("notice without another TUN = %q", lk.Notice)
	}
}

// An exit seen over one family is measured over the other too when STUN saw
// an address of that.
func TestLeakCheckExitOfTheOtherFamily(t *testing.T) {
	v4, v6 := traceServer(t, "203.0.113.9"), traceServer(t, "2606:4700::9")
	h := leakHarness(t, "203.0.113.9")
	h.s.d.httpVia = func(int, time.Duration) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() == trace4URL {
				return rewriteRT{v4.URL}.RoundTrip(r)
			}
			return rewriteRT{v6.URL}.RoundTrip(r)
		})}
	}
	takeTUN(t, h)
	rtc := itemByName(runLeak(t, h).Items, model.LeakItemWebRTC)
	if rtc.Status != model.LeakOK || rtc.Rows[1].Value != "2606:4700::9, 203.0.113.9" {
		t.Fatalf("WebRTC = %+v", rtc)
	}
}

// The exit of before is shown and not judged by, but for the one case.
func TestLeakCheckOldExit(t *testing.T) {
	h := leakHarness(t, "203.0.113.9")
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return clientTo(traceServer(t, "")) }
	takeTUN(t, h)
	h.s.mu.Lock()
	h.s.state.routes = []model.ExitRoute{{Main: true, Exit: model.ExitInfo{Exit: model.EndpointInfo{IP: "203.0.113.9"}}}}
	h.s.mu.Unlock()
	lk := runLeak(t, h)
	if typ := itemByName(lk.Items, model.LeakItemIPType); typ.Status != model.LeakUnknown || !strings.Contains(typ.Rows[0].Value, "上次测得 203.0.113.9") || !strings.Contains(typ.Detail, "HTTP 503") {
		t.Errorf("IP 类型 = %+v", typ)
	}
	if rtc := itemByName(lk.Items, model.LeakItemWebRTC); rtc.Status != model.LeakOK || !strings.Contains(rtc.Summary, "上次测得") {
		t.Errorf("WebRTC = %+v", rtc)
	}
	h.s.forgetYou()
	if rtc := itemByName(runLeak(t, h).Items, model.LeakItemWebRTC); rtc.Status != model.LeakUnknown {
		t.Errorf("WebRTC without our address = %+v", rtc)
	}
}

// A result is marked outdated once what it was measured under has changed,
// and stays so.
func TestLeakJudgementsStale(t *testing.T) {
	h := leakHarness(t, "1.2.3.4")
	h.s.mu.Lock()
	h.s.state.net.Interface, h.s.state.net.Gateway = "", "192.168.1.1"
	h.s.mu.Unlock()
	edit := func(f func(st *state)) {
		h.s.mu.Lock()
		f(&h.s.state)
		h.s.mu.Unlock()
	}
	for _, c := range []struct {
		name     string
		do, undo func(st *state)
		stale    bool
	}{
		{"tun", func(st *state) { st.st.TUN = true }, func(st *state) { st.st.TUN = false }, true},
		{"system proxy", func(st *state) { st.st.SystemProxy = true }, func(st *state) { st.st.SystemProxy = false }, true},
		{"mode", func(st *state) { st.st.Mode = model.ModeGlobal }, func(st *state) { st.st.Mode = model.ModeRule }, true},
		{"gateway", func(st *state) { st.net.Gateway = "10.0.0.1" }, func(st *state) { st.net.Gateway = "192.168.1.1" }, true},
		{"interface now known", func(st *state) { st.net.Interface = "Wi-Fi (en0)" }, func(st *state) { st.net.Interface = "" }, false},
	} {
		if lk := runLeak(t, h); lk.Stale != "" || len(lk.Items) != 5 {
			t.Fatalf("%s: a new result = %+v", c.name, lk)
		}
		edit(c.do)
		lk := h.s.LeakCheck()
		edit(c.undo)
		if (lk.Stale != "") != c.stale || h.s.LeakCheck().Stale != lk.Stale || len(lk.Items) != 5 {
			t.Errorf("%s: stale %q, after going back %q", c.name, lk.Stale, h.s.LeakCheck().Stale)
		}
		if c.stale && lk.Stale != "网络或设置已变化，请重新检测" {
			t.Errorf("%s: %q", c.name, lk.Stale)
		}
	}
}

// A check of its own is voided by a network change on the way: what it still
// finds is dropped, its requests end, and another one can start at once.
func TestLeakCheckVoidedByNetworkChange(t *testing.T) {
	h := leakHarness(t, "")
	started, ended := make(chan struct{}, 1), make(chan struct{})
	slow := func(ctx context.Context) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		close(ended)
		return "", ctx.Err()
	}
	h.s.d.stun = slow
	done := make(chan error, 1)
	go func() { done <- h.s.RunLeakCheck() }()
	<-started
	h.s.staleLeak("网络已变化")
	if lk := h.s.LeakCheck(); lk.Checking || lk.Error != "网络已变化" || len(lk.Items) != 0 {
		t.Fatalf("voided = %+v", lk)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the requests of a voided check must end")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if lk := h.s.LeakCheck(); len(lk.Items) != 0 || !lk.CheckedAt.IsZero() {
		t.Fatalf("a voided check published %+v", lk)
	}
	h.s.d.stun = func(context.Context) (string, error) { return "", netx.ErrSTUNUnreachable }
	if lk := runLeak(t, h); lk.Error != "" || lk.Stale != "" || len(lk.Items) != 5 {
		t.Fatalf("the next check = %+v", lk)
	}
	h.s.staleLeak("")
	if lk := h.s.LeakCheck(); lk.Stale != "网络或设置已变化，请重新检测" || len(lk.Items) != 5 {
		t.Fatalf("after a change = %+v", lk)
	}
}

// Changing the network drops the public address of the old one before the
// new one is known.
func TestLeakForgetsYouOnNetworkChange(t *testing.T) {
	h := leakHarness(t, "1.2.3.4")
	h.loc.directErr = func() error { return errors.New("offline") }
	h.s.recheckFor([]string{"network"})
	if y := h.s.You(); y != nil {
		t.Fatalf("You() after a network change = %+v", y)
	}
	rtc := itemByName(runLeak(t, h).Items, model.LeakItemWebRTC)
	if rtc.Status != model.LeakUnknown || rtc.Rows[2].Value != "—" {
		t.Fatalf("WebRTC without our address = %+v", rtc)
	}
}

// Phones: the VPN stands for the TUN, whatever the TUN setting says, and no
// text sends the user to a setting a phone does not have.
func TestLeakJudgementsPhone(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })
	var phone, android atomic.Bool // the service reads them on its own goroutines
	onPhone, onAndroid = phone.Load, android.Load
	h := leakHarness(t, "203.0.113.9")
	h.s.d.routeTo, h.s.d.v6Route, h.s.d.physicalDNS = nil, nil, nil
	if err := os.WriteFile(h.s.runtime, []byte("ipv6: true\ndns:\n  enhanced-mode: fake-ip\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.s.mu.Lock()
	h.s.state.runtimeDNS = parseRuntimeDNS([]byte("dns:\n  enhanced-mode: fake-ip\n"))
	h.s.mu.Unlock()
	phone.Store(true)
	h.s.forgetYou() // a phone has no way to measure it

	noDesktop := func(items []model.LeakItem) {
		t.Helper()
		for _, it := range items {
			for _, bad := range []string{"开启 TUN", "系统代理", "Lanflow 的 TUN", "TUN 已"} {
				if strings.Contains(it.Summary+it.Detail, bad) {
					t.Errorf("%s speaks of %q: %+v", it.Name, bad, it)
				}
			}
		}
	}
	lk := runLeak(t, h)
	noDesktop(lk.Items)
	want := map[string]string{"DNS": model.LeakOK, "IPv6": model.LeakOK, model.LeakItemWebRTC: model.LeakUnknown, model.LeakItemDNSCmp: model.LeakOK, model.LeakItemIPType: model.LeakOK}
	for name, status := range want {
		if it := itemByName(lk.Items, name); it.Status != status {
			t.Errorf("iOS %s = %+v, want %s", name, it, status)
		}
	}
	// Real addresses do not tell who resolved the name.
	h.s.d.appDNS = func(context.Context, string, string, string) ([]string, error) { return []string{"104.16.123.96"}, nil }
	h.s.d.stun6 = func(context.Context) (string, error) { return "2001:db8::9", nil }
	h.s.d.localAddrs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("2001:db8::1")} }
	lk = runLeak(t, h)
	noDesktop(lk.Items)
	if it := itemByName(lk.Items, "DNS"); it.Status != model.LeakUnknown {
		t.Errorf("iOS DNS with real addresses = %+v", it)
	}
	if it := itemByName(lk.Items, model.LeakItemWebRTC); it.Status != model.LeakFail || !strings.Contains(it.Detail, "VPN 已连接") {
		t.Errorf("iOS WebRTC from its own address = %+v", it)
	}

	// Android measures only its own path, so it measures nothing.
	android.Store(true)
	h.s.d.appDNS = func(context.Context, string, string, string) ([]string, error) {
		t.Error("asked a resolver")
		return nil, nil
	}
	h.s.d.stun = func(context.Context) (string, error) { t.Error("asked STUN"); return "", nil }
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { t.Error("asked over IPv6"); return failingClient() }
	lk = runLeak(t, h)
	noDesktop(lk.Items)
	if len(lk.Items) != 5 {
		t.Fatalf("Android items = %+v", lk.Items)
	}
	for _, it := range lk.Items {
		if it.Name != model.LeakItemIPType && (it.Status != model.LeakUnknown || it.Summary != "Lanflow 自身不走 VPN，无法代表其他应用") {
			t.Errorf("Android %s = %+v", it.Name, it)
		}
	}
}
