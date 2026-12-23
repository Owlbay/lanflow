package app

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/sysdns"
)

// 泄漏检查 (docs/design.md §5.7, docs/advanced.md §5): does anything bypass
// the proxy? Five checks, run on demand, using only the data sources the
// design allows (the core's resolver, the system resolver, one public
// resolver, public STUN servers, the bundled ASN database and the
// Cloudflare trace used for the exit map; no third-party IP sites):
//
//   - DNS: resolve a name the way applications do (system resolver) and
//     see whether the answer came from the core (a Fake-IP, or the system
//     DNS pointing at the core's listener), compared with the core's own
//     answer.
//   - IPv6: request the trace over IPv6 only, without a proxy, as an
//     application that ignores the system proxy would, and compare the
//     reported address with the proxied exit. Its details also say whether
//     the network translates IPv4 for IPv6 hosts (NAT64 / DNS64).
//   - WebRTC: send a STUN Binding Request over plain UDP, as a browser's
//     WebRTC stack does (it ignores the system proxy), and compare the
//     address the STUN server saw with the proxied exit and the real IP.
//   - IP 类型: the ASN / organisation of the proxied exit and of the real
//     IP, and whether each looks like a data centre or a network operator.
//   - DNS 对比: the answers of the core, the system resolver and a public
//     resolver side by side, flagging a system answer that matches neither
//     (hijack / pollution).
//
// An item is only called fine, or a leak, on direct evidence; whatever this
// run could not tell is LeakUnknown. Who takes the traffic, Lanflow's TUN or
// another one, and which addresses are this machine's is in leak_path.go.

const (
	leakTimeout  = 25 * time.Second
	leakTestHost = "www.cloudflare.com" // the trace host: resolvable everywhere, no tracking
	// leakPublicDNS is the public resolver of the DNS comparison, asked
	// directly over UDP (reachable from mainland China, no proxy needed).
	leakPublicDNS = "223.5.5.5:53"
)

var errLeakBusy = i18n.Error("泄漏检查正在进行中，请稍候。")

// LeakCheck returns the state of the last / running leak check. A result
// measured under another mode, system proxy, TUN or network is marked
// outdated here, for good.
func (s *Service) LeakCheck() model.LeakResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	lk := &s.state.leak
	if len(lk.Items) > 0 && lk.Stale == "" && !s.state.leakBasis.same(s.leakBasisLocked()) {
		lk.Stale = i18n.T("网络或设置已变化，请重新检测")
	}
	out := *lk
	out.Items = append([]model.LeakItem(nil), lk.Items...)
	return out
}

// RunLeakCheck runs every check and publishes the result through
// LeakCheck() (TopicNet). It blocks until done (the UI runs it off thread).
func (s *Service) RunLeakCheck() error { return s.RunLeakCheckWith("") }

// RunLeakCheckWith is RunLeakCheck with the user's domain (may be "")
// added to the DNS comparison.
func (s *Service) RunLeakCheckWith(domain string) error {
	ctx, cancel := s.svcCtx(leakTimeout)
	defer cancel()
	return s.leakCheck(ctx, domain, nil)
}

// leakCheck is the check for RunLeakCheckWith and, with run set, for a
// ProbeAll. Ending that run ends the check too (endLeakLocked): the
// previous result stays and what this one still finds is dropped.
func (s *Service) leakCheck(ctx context.Context, domain string, run *probeRun) error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.Lock()
	if run != nil && !s.state.probe.runs[run] {
		s.mu.Unlock()
		return nil
	}
	if s.state.leak.Checking {
		s.mu.Unlock()
		return errLeakBusy
	}
	s.state.leakGen++
	gen := s.state.leakGen
	if run != nil {
		run.leakGen = gen
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.state.leakCancel = cancel
	s.state.leak.Checking, s.state.leak.Error = true, ""
	basis := s.leakBasisLocked()
	st := s.state.st
	port := s.state.settings.MixedPort
	netInfo := s.state.net
	rd := s.state.runtimeDNS
	var you model.EndpointInfo
	if s.state.you != nil {
		you = *s.state.you
	}
	var mainExit string
	for _, r := range s.state.routes {
		if r.Main {
			mainExit = r.Exit.Exit.IP
		}
	}
	s.mu.Unlock()
	s.em.emit(TopicNet)

	var items []model.LeakItem
	notice := ""
	if st.Mode == model.ModeDirect {
		skip := i18n.T("直连模式下所有流量都不经过代理，无需检查。切换到规则或全局模式后再检查。")
		summary := i18n.T("当前为直连模式")
		items = []model.LeakItem{
			{Name: "DNS", Status: model.LeakSkipped, Summary: summary, Detail: skip},
			{Name: "IPv6", Status: model.LeakSkipped, Summary: summary, Detail: skip},
			{Name: model.LeakItemWebRTC, Status: model.LeakSkipped, Summary: summary, Detail: skip},
			{Name: model.LeakItemIPType, Title: i18n.T("IP 类型"), Status: model.LeakSkipped, Summary: summary, Detail: skip},
			{Name: model.LeakItemDNSCmp, Title: i18n.T("DNS 对比"), Status: model.LeakSkipped, Summary: summary, Detail: skip},
		}
	} else {
		items, notice = s.runLeakChecks(ctx, st, netInfo, rd, port, you, mainExit, leakDomain(domain))
	}

	s.mu.Lock()
	live := s.state.leakGen == gen
	if live {
		s.state.leak = model.LeakResult{Items: items, Notice: notice, CheckedAt: s.d.now()}
		s.state.leakBasis = basis
	}
	s.mu.Unlock()
	if live {
		s.em.emit(TopicNet)
	}
	return nil
}

// endLeakLocked voids the check numbered gen, cancels its requests and
// reports whether it was still going; call with mu held.
func (s *Service) endLeakLocked(gen uint64) bool {
	if gen == 0 || s.state.leakGen != gen || !s.state.leak.Checking {
		return false
	}
	s.state.leakGen++
	s.state.leak.Checking = false
	if s.state.leakCancel != nil {
		s.state.leakCancel()
	}
	return true
}

// leakExit is the address, or the addresses, traffic through the proxy
// leaves from.
type leakExit struct {
	addrs []netip.Addr // measured in this run, one of a family
	err   error        // why there are none
	old   netip.Addr   // the exit as last measured before, invalid when unknown
}

// like returns the exit of a's family.
func (e leakExit) like(a netip.Addr) (netip.Addr, bool) {
	for _, x := range e.addrs {
		if x.Is4() == a.Is4() {
			return x, true
		}
	}
	return netip.Addr{}, false
}

// runLeakChecks runs the probes concurrently (each has its own network
// round trips) and returns the items in display order, and what is to be
// said above them.
func (s *Service) runLeakChecks(ctx context.Context, st model.Status, n model.NetInfo, rd runtimeDNS, port int, you model.EndpointInfo, mainExit, domain string) ([]model.LeakItem, string) {
	exit := leakExit{}
	if a, err := netip.ParseAddr(mainExit); err == nil {
		exit.old = a.Unmap()
	}
	measureExit := func(url string) (netip.Addr, error) {
		return fetchTraceIP(ctx, s.d.httpVia(port, leakTimeout), url)
	}
	firstExit := func() {
		a, err := measureExit(s.traceURL())
		if err != nil {
			exit.err = err
			return
		}
		exit.addrs = []netip.Addr{a}
	}
	if onAndroid() {
		firstExit()
		return append(androidLeakItems(), ipTypeItem(s.ipTypeProbe(exit, you)), androidLeakItem(model.LeakItemDNSCmp, i18n.T("DNS 对比"))), ""
	}

	rt := s.leakRuntime()
	path := s.leakPath(ctx, st.TUN, rt)
	own := s.ownAddrs(you.IP)
	var (
		wg                       sync.WaitGroup
		dnsItem, v6Item, cmpItem model.LeakItem
		nat64                    model.LeakRow
		rtc                      = webrtcProbe{path: path, own: own}
		seen4, seen6             string
		err6                     error
	)
	wg.Add(6)
	go func() { // the system resolver vs. the core, then the comparison
		defer wg.Done()
		p := s.dnsProbe(ctx, path, rt, st, n, rd)
		dnsItem = dnsLeakItem(p)
		cmpItem = s.dnsCompare(ctx, p, domain)
	}()
	go func() { // IPv6
		defer wg.Done()
		v6Item = ipv6LeakItem(s.ipv6Probe(ctx, path, own, st.SystemProxy))
	}()
	go func() { // a detail of the IPv6 item
		defer wg.Done()
		nat64 = s.nat64Row(ctx, path, listenAddr(rd.Listen), n.DNS)
	}()
	go func() { // the proxied exit, shared by WebRTC and IP 类型
		defer wg.Done()
		firstExit()
	}()
	go func() { // STUN over plain UDP
		defer wg.Done()
		stun := s.d.stun
		if stun == nil {
			stun = func(ctx context.Context) (string, error) { return realSTUN(ctx, "udp4") }
		}
		seen4, rtc.err = stun(ctx)
	}()
	go func() {
		defer wg.Done()
		if s.d.stun6 != nil {
			seen6, err6 = s.d.stun6(ctx)
		}
	}()
	wg.Wait()
	if rtc.err == nil {
		rtc.see(seen4)
	}
	if err6 == nil {
		rtc.see(seen6)
	}
	// An exit with both families shows one of them; the other is asked for
	// when there is something to compare with it.
	for _, a := range rtc.seen {
		if _, ok := exit.like(a); ok || len(exit.addrs) == 0 {
			continue
		}
		url := trace4URL
		if a.Is6() {
			url = trace6URL
		}
		if x, err := measureExit(url); err == nil && x.Is4() == a.Is4() {
			exit.addrs = append(exit.addrs, x)
		}
	}
	rtc.exit = exit
	v6Item.Rows = append(v6Item.Rows, nat64)
	return []model.LeakItem{dnsItem, v6Item, webrtcLeakItem(rtc), ipTypeItem(s.ipTypeProbe(exit, you)), cmpItem}, path.otherTUNNotice()
}

// androidLeakItems are the items of the checks that look at the path of
// this program's own connections, but for the DNS comparison. Android leaves
// the app out of its own VPN, so nothing is measured.
func androidLeakItems() []model.LeakItem {
	return []model.LeakItem{androidLeakItem("DNS", ""), androidLeakItem("IPv6", ""), androidLeakItem(model.LeakItemWebRTC, "")}
}

func androidLeakItem(name, title string) model.LeakItem {
	return model.LeakItem{Name: name, Title: title, Status: model.LeakUnknown,
		Summary: i18n.T("澜流自身不走 VPN，无法代表其他应用"),
		Detail:  i18n.T("澜流自己的连接不经过它建立的 VPN，在这里测到的只是澜流的直连路径，不能说明其他应用的流量是否经过 VPN，所以没有检测。")}
}

// realSTUN asks netx.STUNServers directly (no proxy, like WebRTC) over
// network, "udp4" or "udp6".
func realSTUN(ctx context.Context, network string) (string, error) {
	addr, err := netx.STUNPublicIPOver(ctx, network, nil, nil)
	if err != nil {
		return "", err
	}
	return addr.String(), nil
}

// leakDomain cleans the user's domain for the DNS comparison: a URL or a
// host with a path becomes its host; anything unusable becomes "".
func leakDomain(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			s = u.Hostname()
		}
	}
	s = strings.TrimSuffix(strings.SplitN(s, "/", 2)[0], ".")
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	if s == "" || s == leakTestHost || strings.ContainsAny(s, " \t\"'<>") || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return ""
	}
	return s
}

// dnsProbe is what the DNS check observed; dnsLeakItem turns it into words.
type dnsProbe struct {
	path          leakPath
	sysProxy      bool
	fakeIP        bool       // the effective DNS runs in fake-ip mode
	fakeRange     *net.IPNet // nil = default
	listen        string     // the core's DNS listener ("host:port"), "" when none
	sysDNS        []string   // the system's DNS servers
	intoTUN       bool       // all of them are reached through Lanflow's TUN
	sysAnswers    []string   // what the system resolver returned for leakTestHost
	sysErr        error
	coreAnswers   []string // what the core's resolver returned: real addresses
	coreErr       error
	listenAnswers []string // what the core's listener returned: Fake-IPs where it gives them; nil when not asked
}

func (s *Service) dnsProbe(ctx context.Context, path leakPath, rt leakRuntime, st model.Status, n model.NetInfo, rd runtimeDNS) dnsProbe {
	p := dnsProbe{path: path, sysProxy: st.SystemProxy, fakeIP: rd.FakeIP, fakeRange: rd.FakeRange, listen: listenAddr(rd.Listen), sysDNS: n.DNS}
	p.intoTUN = s.dnsIntoTUN(ctx, path, rt, n.DNS)
	p.sysAnswers, p.sysErr = s.appDNS(ctx, "", leakTestHost, "A")
	p.coreAnswers, p.coreErr = s.coreDNS(ctx, leakTestHost)
	if path.tun && p.fakeIP && p.listen != "" {
		p.listenAnswers, _ = s.appDNS(ctx, p.listen, leakTestHost, "A")
	}
	return p
}

// viaListener reports that the system asks the core's DNS listener.
func (p dnsProbe) viaListener() bool { return p.listen != "" && pointsAt(p.sysDNS, p.listen) }

// isFakeIP reports whether the answers are Fake-IPs, whoever gave them.
func (p dnsProbe) isFakeIP(answers []string) bool {
	return allFakeIP(answers, p.fakeRange) || allFakeIP(answers, nil)
}

// fakeOurs reports that the Fake-IPs the system resolver returned are
// Lanflow's: the core gives the same one for the name, or the system's
// queries go into Lanflow's TUN. Being in the range proves nothing, every
// proxy client uses the same one.
func (p dnsProbe) fakeOurs() bool {
	if !p.path.tun || p.path.other != "" || !p.fakeIP || !allFakeIP(p.sysAnswers, p.fakeRange) {
		return false
	}
	if len(p.listenAnswers) > 0 {
		return overlaps(p.sysAnswers, p.listenAnswers)
	}
	return p.path.v4 == routeOurs && p.intoTUN
}

// appDNS resolves name's qtype records through server ("" = system resolver)
// within appDNSTimeout.
func (s *Service) appDNS(ctx context.Context, server, name, qtype string) ([]string, error) {
	actx, cancel := context.WithTimeout(ctx, appDNSTimeout)
	defer cancel()
	return s.d.appDNS(actx, server, name, qtype)
}

// coreDNS resolves name's A records through the core's resolver.
func (s *Service) coreDNS(ctx context.Context, name string) ([]string, error) {
	cctx, cancel := context.WithTimeout(ctx, ctrlTimeout)
	defer cancel()
	r, err := s.d.ctrl.DNSQuery(cctx, name, "A")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, a := range r.Answer {
		out = append(out, a.Data)
	}
	return out, nil
}

// dnsLeakItem judges the DNS path from what was observed.
func dnsLeakItem(p dnsProbe) model.LeakItem {
	item := model.LeakItem{Name: "DNS"}
	sysDNS := strings.Join(p.sysDNS, ", ")
	if sysDNS == "" {
		sysDNS = i18n.T("未知")
	}
	answers := strings.Join(p.sysAnswers, ", ")
	switch {
	case len(p.sysAnswers) == 0:
		item.Status = model.LeakUnknown
		item.Summary = i18n.Tf("系统解析器无法解析 %s", leakTestHost)
		item.Detail = i18n.Tf("无法判断 DNS 请求的去向（%v）。请检查网络连接后重试。", shortErr(errOrUnknown(p.sysErr)))
	case p.viaListener():
		item.Status = model.LeakOK
		item.Summary = i18n.Tf("系统 DNS 指向澜流的 DNS 服务（%s）", p.listen)
		item.Detail = i18n.T("应用的域名查询先到内核的 DNS 服务，再由内核按设置向上游查询。")
	case p.path.other != "":
		item.Status = model.LeakUnknown
		item.Summary = i18n.T("无法确认 DNS 请求是否经过澜流")
		item.Detail = i18n.Tf("另一个 TUN（%s）正在接管本机流量，系统解析器返回的地址（%s）可能由它给出。", p.path.other, answers)
	case p.fakeOurs():
		item.Status = model.LeakOK
		item.Summary = i18n.T("系统 DNS 请求经过澜流")
		item.Detail = i18n.T("系统解析器返回的是澜流分配的 Fake-IP，说明应用的域名查询已由内核处理，不会直接发给运营商的 DNS。")
	case p.isFakeIP(p.sysAnswers) && !p.path.tun:
		// Nothing routes the system resolver to the core: another fake-ip
		// proxy is answering.
		item.Status = model.LeakWarn
		item.Summary = i18n.T("系统 DNS 的 Fake-IP 不是澜流分配的")
		item.Detail = i18n.Tf("系统解析器返回了 Fake-IP（%s），但澜流的 TUN 未开启、系统 DNS（%s）也不指向澜流，这些地址来自另一个代理：本机的其他代理软件，或上游网络中的路由器、宿主机。应用的域名查询没有经过澜流。", answers, sysDNS)
	case p.isFakeIP(p.sysAnswers):
		item.Status = model.LeakUnknown
		item.Summary = i18n.T("无法确认系统 DNS 的 Fake-IP 是否由澜流分配")
		item.Detail = i18n.Tf("系统解析器返回了 Fake-IP（%s），但没有证据说明系统 DNS（%s）的查询由澜流回答。路由器等上游网络中的代理也会分配同一段地址。", answers, sysDNS)
	case p.path.tun && p.fakeIP && !p.path.phone && (len(p.listenAnswers) == 0 || p.isFakeIP(p.listenAnswers)):
		item.Status = model.LeakFail
		item.Summary = i18n.T("系统 DNS 请求未经过澜流")
		if sysdns.Supported() {
			item.Detail = i18n.Tf("TUN 已开启，但系统解析器返回了真实地址（%s），说明域名查询绕过了内核，直接发给了系统 DNS（%s）。请在设置 › 代理中开启「自动设置系统 DNS」，或把系统 DNS 改为任意公网地址，让 TUN 接管 53 端口的查询。", answers, sysDNS)
		} else {
			item.Detail = i18n.Tf("TUN 已开启，但系统解析器返回了真实地址（%s），说明域名查询绕过了内核，直接发给了系统 DNS（%s）。请在系统网络设置中把当前连接的 DNS 改为公共 DNS，或检查本机 VPN/防病毒拦截，让 TUN 接管 53 端口的查询。", answers, sysDNS)
		}
	case p.path.tun:
		// Real addresses, where the core gives such too. They are the same
		// everywhere for many names, so that they agree proves nothing.
		item.Status = model.LeakUnknown
		item.Summary = i18n.T("无法确认 DNS 请求是否经过澜流")
		switch {
		case p.path.phone:
			item.Detail = i18n.Tf("系统解析器返回的是真实地址（%s），看不出由谁解析。系统或应用使用加密 DNS（DoH/DoT）时，查询不经过内核的解析。", answers)
		case overlaps(p.sysAnswers, p.coreAnswers):
			item.Detail = i18n.Tf("系统解析器返回的是真实地址（%s），与内核一致，但不能证明查询经过澜流：许多域名在各处都解析到同一组地址。TUN 默认劫持所有发往 53 端口的查询；如果系统 DNS（%s）使用 DoH/DoT，查询会绕过内核。", answers, sysDNS)
		default:
			item.Detail = i18n.Tf("经内核和直接查询系统 DNS 返回的都是真实地址，而两者结果不同（系统：%s；内核：%s）。TUN 默认劫持所有发往 53 端口的查询；如果系统 DNS（%s）使用 DoH/DoT，查询会绕过内核。", answers, answersText(p.coreAnswers, p.coreErr), sysDNS)
		}
	case p.sysProxy:
		item.Status = model.LeakWarn
		item.Summary = i18n.T("仅遵守系统代理的应用由澜流解析域名")
		item.Detail = i18n.Tf("系统代理模式下，浏览器等遵守系统代理的应用把域名交给澜流处理，不会泄漏；不遵守系统代理的程序直接使用系统 DNS（%s）。要让所有应用的 DNS 请求经过澜流，请开启 TUN 模式。", sysDNS)
	default:
		item.Status = model.LeakWarn
		item.Summary = i18n.T("系统代理和 TUN 都未开启")
		item.Detail = i18n.Tf("应用的域名查询直接发给系统 DNS（%s）。开启系统代理或 TUN 模式后再检查。", sysDNS)
	}
	return item
}

// pointsAt reports whether every system DNS server is the core's listener
// host (loopback listeners match any loopback address). The system asks on
// port 53 unless the server names another one: whatever answers there is
// not a listener on some other port.
func pointsAt(servers []string, listen string) bool {
	if len(servers) == 0 {
		return false
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	for _, sv := range servers {
		sv, svPort := strings.TrimSpace(sv), "53"
		if h, p, err := net.SplitHostPort(sv); err == nil {
			sv, svPort = h, p
		}
		if svPort == port && (sv == host || (isLoopback(host) && isLoopback(sv))) {
			continue
		}
		return false
	}
	return true
}

// overlaps reports whether the two answer sets share an address.
func overlaps(a, b []string) bool {
	seen := map[string]bool{}
	for _, x := range a {
		seen[strings.TrimSpace(x)] = true
	}
	for _, y := range b {
		if seen[strings.TrimSpace(y)] {
			return true
		}
	}
	return false
}

// ---- DNS 对比 ----

// dnsAnswers is what the three resolvers returned for one name.
type dnsAnswers struct {
	name                    string
	core, sys, pub          []string
	coreErr, sysErr, pubErr error
	// pubDirect: the public resolver itself answered. While a TUN takes the
	// queries the core, or another proxy, answers in its place.
	pubDirect bool
}

// dnsCompareProbe is what the DNS comparison observed: the three answers
// for each name, plus what the DNS check learned about the system path.
type dnsCompareProbe struct {
	dns   dnsProbe
	names []dnsAnswers
}

// publicDNSAnswers asks leakPublicDNS for name past any TUN; where that
// cannot be done, the way any program would.
func (s *Service) publicDNSAnswers(ctx context.Context, path leakPath, name string) (answers []string, direct bool, err error) {
	if s.d.physicalDNS != nil {
		pctx, cancel := context.WithTimeout(ctx, appDNSTimeout)
		answers, err = s.d.physicalDNS(pctx, leakPublicDNS, name)
		cancel()
		if err == nil && len(answers) > 0 {
			return answers, !allFakeIP(answers, nil), nil
		}
	}
	answers, err = s.appDNS(ctx, leakPublicDNS, name, "A")
	return answers, !path.tun && path.v4 == routePlain && !allFakeIP(answers, nil), err
}

// dnsCompare resolves leakTestHost (reusing the DNS check's system and core
// answers) and the user's domain through the core, the system resolver
// and the public resolver.
func (s *Service) dnsCompare(ctx context.Context, p dnsProbe, domain string) model.LeakItem {
	cp := dnsCompareProbe{dns: p}
	host := dnsAnswers{name: leakTestHost, core: p.coreAnswers, coreErr: p.coreErr, sys: p.sysAnswers, sysErr: p.sysErr}
	host.pub, host.pubDirect, host.pubErr = s.publicDNSAnswers(ctx, p.path, leakTestHost)
	cp.names = append(cp.names, host)
	if domain != "" {
		d := dnsAnswers{name: domain}
		d.core, d.coreErr = s.coreDNS(ctx, domain)
		d.sys, d.sysErr = s.appDNS(ctx, "", domain, "A")
		d.pub, d.pubDirect, d.pubErr = s.publicDNSAnswers(ctx, p.path, domain)
		cp.names = append(cp.names, d)
	}
	return dnsCompareItem(cp)
}

// dnsCompareItem lists the answers side by side and flags a system answer
// that agrees neither with the core nor with the public resolver. Answers
// agree only when they were obtained independently: with TUN on the core may
// have given the system's too.
func dnsCompareItem(p dnsCompareProbe) model.LeakItem {
	item := model.LeakItem{Name: model.LeakItemDNSCmp, Title: i18n.T("DNS 对比"), Status: model.LeakOK}
	var suspicious, foreign, unresolved, alone []string
	agreed := false
	viaCore := p.dns.viaListener()
	for _, a := range p.names {
		prefix := ""
		if len(p.names) > 1 {
			prefix = i18n.Tf("%s：", a.name)
		}
		pub := answersText(a.pub, a.pubErr)
		if len(a.pub) > 0 && !a.pubDirect {
			pub += i18n.T("（可能由 TUN 或 VPN 回答，不作独立对比）")
		}
		item.Rows = append(item.Rows,
			model.LeakRow{Label: i18n.T("内核"), Value: prefix + answersText(a.core, a.coreErr)},
			model.LeakRow{Label: i18n.T("系统解析器"), Value: prefix + answersText(a.sys, a.sysErr)},
			model.LeakRow{Label: i18n.Tf("公共 DNS %s", strings.TrimSuffix(leakPublicDNS, ":53")), Value: prefix + pub},
		)
		withCore, withPub := overlaps(a.sys, a.core), overlaps(a.sys, a.pub)
		switch {
		case len(a.sys) == 0:
			unresolved = append(unresolved, a.name)
		case viaCore, allFakeIP(a.sys, p.dns.fakeRange) && p.dns.fakeOurs():
			// The system answer is the core's: nothing to compare.
		case p.dns.isFakeIP(a.sys):
			foreign = append(foreign, a.name)
		case withPub && a.pubDirect, withCore && !p.dns.path.tun:
			agreed = true
		case len(a.core) == 0 || len(a.pub) == 0:
			unresolved = append(unresolved, a.name)
		case !withCore && !withPub && a.pubDirect:
			suspicious = append(suspicious, a.name)
		default:
			alone = append(alone, a.name)
		}
	}
	sep := i18n.T("、")
	switch {
	case len(suspicious) > 0:
		item.Status = model.LeakWarn
		item.Summary = i18n.Tf("系统解析器对 %s 的结果与内核和公共 DNS 都不同", strings.Join(suspicious, sep))
		if sysdns.Supported() {
			item.Detail = i18n.T("系统 DNS 返回的地址既不是内核解析到的，也不是公共 DNS 解析到的，可能被运营商劫持或污染。CDN 域名在不同地区本来就会返回不同地址，若该域名使用 CDN，这可能是正常现象；若是普通域名，建议开启 TUN 或「自动设置系统 DNS」让查询经过澜流。")
		} else {
			item.Detail = i18n.T("系统 DNS 返回的地址既不是内核解析到的，也不是公共 DNS 解析到的，可能被运营商劫持或污染。CDN 域名在不同地区本来就会返回不同地址，若该域名使用 CDN，这可能是正常现象；若是普通域名，建议开启 TUN 让查询经过澜流。")
		}
	case len(foreign) > 0:
		item.Status = model.LeakUnknown
		item.Summary = i18n.Tf("系统解析器对 %s 返回的是 Fake-IP，无法对比", strings.Join(foreign, sep))
		item.Detail = i18n.T("Fake-IP 不是网站的真实地址，而且不能确认它由澜流分配，详见「DNS」一项。")
	case len(unresolved) > 0:
		item.Status = model.LeakUnknown
		item.Summary = i18n.Tf("无法完成 %s 的解析对比", strings.Join(unresolved, sep))
		item.Detail = i18n.T("至少一路解析没有返回结果（超时或被拦截）。直接发往公共 DNS 的 UDP 查询若总是超时，通常是网络拦截了 53 端口的外部查询。")
	case len(alone) > 0:
		item.Status = model.LeakUnknown
		item.Summary = i18n.Tf("没有两路独立且一致的结果，无法确认 %s", strings.Join(alone, sep))
		item.Detail = i18n.T("系统解析器的查询可能就是由内核回答的，两者相同不能互相印证；公共 DNS 返回了不同的地址，或它的查询也没有绕开 TUN 或 VPN。CDN 域名在不同地区本来就会返回不同地址。")
	case agreed:
		item.Summary = i18n.T("系统解析器的结果与内核或公共 DNS 一致")
		item.Detail = i18n.T("系统解析器与至少一路独立查询返回了相同的地址，没有发现劫持或污染的迹象。内核与公共 DNS 的结果不同属正常现象（内核可能经代理在境外解析）。")
	default:
		item.Summary = i18n.T("由澜流解析，无需对比")
		item.Detail = i18n.T("系统解析器的结果就是内核给出的，运营商的 DNS 没有参与。")
	}
	return item
}

// answersText joins answers, or names the failure.
func answersText(answers []string, err error) string {
	if len(answers) > 0 {
		return strings.Join(answers, ", ")
	}
	if err != nil {
		return i18n.Tf("失败（%v）", shortErr(err))
	}
	return i18n.T("无结果")
}

// shortErr trims a Go net error to its last, most telling part.
func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && i+2 < len(s) {
		s = s[i+2:]
	}
	return s
}

// ---- WebRTC / STUN ----

// webrtcProbe is what the WebRTC check observed.
type webrtcProbe struct {
	path leakPath
	seen []netip.Addr // the addresses STUN servers saw, one of a family
	err  error        // why there is no IPv4 one
	exit leakExit
	own  ownAddrs
}

// see adds an address a STUN server saw.
func (p *webrtcProbe) see(addr string) {
	if a, err := netip.ParseAddr(addr); err == nil {
		p.seen = append(p.seen, a.Unmap())
	}
}

// leakRank orders verdicts for one item: the worst one is shown.
var leakRank = map[string]int{model.LeakOK: 1, model.LeakUnknown: 2, model.LeakWarn: 3, model.LeakFail: 4}

// webrtcLeakItem judges the UDP path from what was observed.
func webrtcLeakItem(p webrtcProbe) model.LeakItem {
	// No answer only says nothing was measured this time.
	item := model.LeakItem{Status: model.LeakUnknown, Summary: i18n.T("STUN 请求没有得到响应"),
		Detail: i18n.T("直接发出的 UDP 探测没有收到任何公共 STUN 服务器的回应：UDP 被网络拦截或 STUN 服务不可达。本次没有测到，无法确认浏览器的 WebRTC 是否会暴露真实 IP。")}
	for i, a := range p.seen {
		if it := p.judge(a); i == 0 || leakRank[it.Status] > leakRank[item.Status] {
			item = it
		}
	}
	item.Name = model.LeakItemWebRTC
	exit := joinAddrs(p.exit.addrs)
	if exit == "" && p.exit.old.IsValid() {
		exit = i18n.Tf("本次未取得，上次测得 %s", p.exit.old)
	}
	direct := ""
	if p.own.public.IsValid() {
		direct = p.own.public.String()
	}
	item.Rows = []model.LeakRow{{Label: i18n.T("STUN 看到"), Value: orDash(joinAddrs(p.seen))}, {Label: i18n.T("代理出口"), Value: orDash(exit)}, {Label: i18n.T("本机公网"), Value: orDash(direct)}}
	return item
}

// judge says what it means that a STUN server saw a. This machine's own
// address comes first: when a rule sends the test host past the proxy, the
// exit measured is this machine's address too.
func (p webrtcProbe) judge(a netip.Addr) model.LeakItem {
	unknown := func(summary, detail string) model.LeakItem {
		return model.LeakItem{Status: model.LeakUnknown, Summary: summary, Detail: detail}
	}
	exit, measured := p.exit.like(a)
	switch {
	case p.own.has(a):
		return p.exposed(a)
	case measured && a == exit, !measured && a == p.exit.old:
		return p.throughExit(a, !measured)
	case !measured && len(p.exit.addrs) > 0:
		return unknown(i18n.T("出口与 STUN 的地址类型不同，无法对比"),
			i18n.Tf("STUN 看到的是 %s，而本次测得的代理出口是 %s，一个是 IPv4，一个是 IPv6，不能直接比较。它也不是已知的本机地址。", a, joinAddrs(p.exit.addrs)))
	case !measured:
		return unknown(i18n.Tf("STUN 看到的地址是 %s，但本次没有取得代理出口地址作对比", a), i18n.T("请稍后重新检查。"))
	}
	detail := i18n.T("UDP 可能从另一条线路出去，例如节点的另一个出口、规则为 STUN 选择的其他节点，或运营商 NAT 的不同地址。本次无法确认它是否暴露真实 IP。")
	if !p.own.known(a, p.path) {
		detail += i18n.T("没有取得本机的同类公网地址，也不能排除它就是本机地址。")
	}
	return unknown(i18n.Tf("STUN 看到的地址（%s）不是代理出口，来源无法确认", a), detail)
}

// exposed is the verdict when a is this machine's own address.
func (p webrtcProbe) exposed(a netip.Addr) model.LeakItem {
	browser := i18n.T("也可以在浏览器中限制 WebRTC：Chrome/Edge 可安装 WebRTC 控制类扩展（或 uBlock Origin 的「阻止 WebRTC 泄漏本地 IP」），Firefox 可在 about:config 中把 media.peerconnection.enabled 设为 false。")
	it := model.LeakItem{Status: model.LeakWarn, Summary: i18n.Tf("浏览器的 WebRTC 会暴露真实 IP（%s）", a)}
	if p.path.tun {
		it.Status, it.Summary = model.LeakFail, i18n.Tf("WebRTC 暴露了真实 IP（%s）", a)
	}
	switch {
	case p.path.phone:
		it.Detail = i18n.T("VPN 已连接，但直接发出的 UDP 仍从本机地址出去，没有经过代理。请检查节点是否支持 UDP、规则是否让 STUN 直连、订阅或覆写中是否禁用了 UDP 转发（udp: false）。")
		return it
	case p.path.other != "":
		it.Detail = i18n.Tf("直接发出的 UDP 从本机公网地址出去，没有经过代理。另一个 TUN（%s）正在接管本机流量，请先关闭它，再开启澜流的 TUN 后重新检测。", p.path.other)
	case p.path.tun:
		it.Detail = i18n.T("TUN 已开启，但直接发出的 UDP 仍从本机公网地址出去，没有经过代理。请检查节点是否支持 UDP、规则是否让 STUN 直连、订阅或覆写中是否禁用了 UDP 转发（udp: false），以及 fake-ip-filter 是否放行了 STUN 域名。")
	default:
		it.Detail = i18n.T("系统代理模式只覆盖 TCP 的 HTTP/HTTPS 请求，而浏览器的 WebRTC 直接用 UDP 向 STUN 服务器询问公网地址，网站可借此拿到真实 IP。要堵住这个口子，请开启 TUN 模式让 UDP 也经过澜流。")
	}
	it.Detail += " " + browser
	return it
}

// throughExit is the verdict when a is the proxy's exit, as measured in this
// run or, with old set, before.
func (p webrtcProbe) throughExit(a netip.Addr, old bool) model.LeakItem {
	it := model.LeakItem{Status: model.LeakUnknown}
	owner := p.path.v4
	if a.Is6() {
		owner = p.path.v6
	}
	switch {
	case !p.own.known(a, p.path):
		it.Summary = i18n.Tf("STUN 看到的地址与代理出口相同（%s），但不知道本机公网地址", a)
		it.Detail = i18n.T("测试域名如果按规则直连，测得的代理出口就是本机地址。没有取得本机公网地址作对比，不能排除这种情况。")
	case p.path.other != "":
		it.Summary = i18n.T("UDP 从代理出口出去，但不是澜流接管的")
		it.Detail = i18n.Tf("另一个 TUN（%s）正在接管本机流量，它的出口与澜流相同。它关闭后，浏览器的 WebRTC 可能暴露真实 IP。", p.path.other)
	case !p.path.tun:
		it.Status = model.LeakWarn
		it.Summary = i18n.T("UDP 从代理出口出去，但不是澜流接管的")
		it.Detail = i18n.T("澜流的 TUN 没有开启，不处理直接发出的 UDP；它由另一个代理（如本机的其他代理软件或路由器）送到了同一个出口。那个代理关闭后，浏览器的 WebRTC 可能暴露真实 IP。")
	case owner != routeOurs:
		it.Summary = i18n.T("UDP 从代理出口出去，但无法确认由澜流接管")
		it.Detail = i18n.T("没有能确认系统的默认路由属于澜流的 TUN。STUN 服务器看到的是代理出口地址，本次没有暴露真实 IP。")
	case old:
		it.Status = model.LeakOK
		it.Summary = i18n.Tf("WebRTC（UDP）流量经过澜流，与上次测得的代理出口一致（%s）", a)
		it.Detail = i18n.T("本次没有取得代理出口。STUN 服务器看到的地址与上次测得的出口相同，也不是本机公网地址，说明直接发出的 UDP 已被接管。")
	default:
		it.Status = model.LeakOK
		it.Summary = i18n.Tf("WebRTC（UDP）流量经过澜流，出口 %s", a)
		it.Detail = i18n.T("STUN 服务器看到的是代理出口地址，说明直接发出的 UDP 已被接管；浏览器的 WebRTC 不会暴露真实 IP。")
	}
	return it
}

func joinAddrs(addrs []netip.Addr) string {
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = a.String()
	}
	return strings.Join(out, ", ")
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ---- IP 类型 ----

// ipTypeProbe is what the IP-type check has: the proxied exit and the
// real endpoint with their ASN data.
type ipTypeProbe struct {
	exit    model.EndpointInfo
	exitErr error
	old     model.EndpointInfo // the exit as measured before, when exit is unknown
	direct  model.EndpointInfo // IP "" when unknown
}

// ipTypeProbe looks the addresses up in the bundled ASN database.
func (s *Service) ipTypeProbe(exit leakExit, you model.EndpointInfo) ipTypeProbe {
	p := ipTypeProbe{exitErr: exit.err}
	if len(exit.addrs) > 0 {
		p.exit = s.d.loc.Lookup(exit.addrs[0].String())
	} else if exit.old.IsValid() {
		p.old = s.d.loc.Lookup(exit.old.String())
	}
	if you.IP != "" {
		p.direct = s.d.loc.Lookup(you.IP)
		if p.direct.ASN == "" {
			p.direct.ASN = you.ASN
		}
		if p.direct.ISP == "" {
			p.direct.ISP = you.ISP
		}
	}
	return p
}

// ipTypeItem describes both endpoints; it is informational (OK) unless
// the exit could not be determined.
func ipTypeItem(p ipTypeProbe) model.LeakItem {
	item := model.LeakItem{Name: model.LeakItemIPType, Title: i18n.T("IP 类型"), Status: model.LeakOK}
	exit := endpointLineOrEmpty(p.exit)
	if p.exit.IP == "" {
		item.Status = model.LeakUnknown
		item.Summary = i18n.T("无法获取代理出口地址")
		if gotAnswer(p.exitErr) { // so the node works
			item.Detail = i18n.Tf("经代理的请求收到了回应，但没有得到地址：%v。请稍后重新检查。", p.exitErr)
		} else {
			item.Detail = i18n.Tf("经代理请求 Cloudflare 失败（%v）。请确认当前节点可用后重新检查。", shortErr(errOrUnknown(p.exitErr)))
		}
		if p.old.IP != "" {
			exit = i18n.Tf("本次未取得，上次测得 %s", endpointLine(p.old))
		}
	} else {
		item.Summary = i18n.Tf("出口 %s", endpointLine(p.exit))
		switch locate.Kind(p.exit.ASN, p.exit.ISP) {
		case model.IPKindDatacenter:
			item.Detail = i18n.T("出口属于云服务 / 机房网络，流媒体和风控系统容易把它识别为代理；需要更「纯净」的出口时可换用家宽或原生 IP 节点。")
		case model.IPKindISP:
			item.Detail = i18n.T("出口属于运营商网络。名称只能说明网络归属，证明不了它是住宅线路。")
		default:
			item.Detail = i18n.T("ASN 数据库中没有这个地址的归属信息，无法判断类型；更新地理数据库后可再试。")
		}
	}
	item.Rows = []model.LeakRow{{Label: i18n.T("代理出口"), Value: orDash(exit)}, {Label: i18n.T("本机公网"), Value: orDash(endpointLineOrEmpty(p.direct))}}
	return item
}

func endpointLineOrEmpty(ep model.EndpointInfo) string {
	if ep.IP == "" {
		return ""
	}
	return endpointLine(ep)
}

func errOrUnknown(err error) error {
	if err == nil {
		return errors.New(i18n.T("未知"))
	}
	return err
}

// ---- IPv6 ----

// ipv6Probe is what the IPv6 check observed.
type ipv6Probe struct {
	path     leakPath
	own      ownAddrs
	sysProxy bool
	seen     netip.Addr // the address Cloudflare saw for an IPv6-only direct request
	err      error      // why there is none
}

func (s *Service) ipv6Probe(ctx context.Context, path leakPath, own ownAddrs, sysProxy bool) ipv6Probe {
	p := ipv6Probe{path: path, own: own, sysProxy: sysProxy}
	direct6 := s.d.httpDirect6
	if direct6 == nil {
		direct6 = directIPv6Client
	}
	p.seen, p.err = fetchTraceIP(ctx, direct6(leakTimeout), s.traceURL())
	return p
}

// ipv6LeakItem judges the IPv6 path from what was observed. The routing
// table says who takes IPv6 connections, whether or not anything answered
// this time: a default route on a physical interface with no TUN route
// covering IPv6 is a bypass (the packets left, as a LAN with a ULA and NAT66
// shows). An answer proves that there is IPv6; a failure proves nothing
// unless the table, or the system, says that there is no way out.
func ipv6LeakItem(p ipv6Probe) model.LeakItem {
	item := model.LeakItem{Name: "IPv6", Status: model.LeakUnknown}
	own, reached := p.own.has(p.seen), p.err == nil || gotAnswer(p.err)
	ours := p.path.tun && p.path.v6 == routeOurs
	fix := i18n.T("澜流默认让 TUN 同时接管 IPv6；请检查订阅或覆写中是否设置了 ipv6: false、改动了 tun.inet6-address 或 tun.route-address，改好后重启内核再检查。临时的办法是在系统网络设置中关闭 IPv6。")
	// How a direct connection turned out, for the cases it is about one.
	result := i18n.Tf("本次请求从 %s 出去", p.seen)
	if p.err != nil {
		result = i18n.Tf("本次请求没有得到地址：%v", shortErr(p.err))
	}
	switch {
	case p.path.v6 == routeOther && !own:
		item.Summary = i18n.T("无法确认 IPv6 流量是否经过澜流")
		item.Detail = i18n.Tf("另一个 TUN（%s）正在接管本机的 IPv6 流量。%s。", p.path.other, result)
	case p.path.tun && p.path.v6 == routePlain && p.path.v6Iface != "" && own:
		item.Status = model.LeakFail
		item.Summary = i18n.T("IPv6 流量绕过了代理")
		item.Detail = i18n.Tf("强制走 IPv6 的请求直接从本机地址 %s 出去，而不是代理节点。TUN 没有接管 IPv6，支持 IPv6 的网站会被应用直接连接。", p.seen) + " " + fix
	case p.path.tun && p.path.v6 == routePlain && p.path.v6Iface != "":
		item.Status = model.LeakWarn // open, though nothing got out this time
		if reached {
			item.Status = model.LeakFail
		}
		item.Summary = i18n.Tf("IPv6 路由绕过了 TUN（%s）", p.path.v6Iface)
		item.Detail = i18n.Tf("本机经 %s 有 IPv6 默认路由，而 TUN 没有接管 IPv6（::/0 不经过 TUN）。支持 IPv6 的网站会被应用直接连接，不经过代理。%s。", p.path.v6Iface, result) + " " + fix
	case ours && p.err == nil && own:
		item.Status = model.LeakWarn
		item.Summary = i18n.T("IPv6 已进入澜流，但按规则直连")
		item.Detail = i18n.Tf("系统的 IPv6 路由指向澜流，测试请求却从本机地址 %s 出去：规则让 %s 直连。要让它走代理，请修改对应的规则。", p.seen, leakTestHost)
	case ours && p.err == nil && !p.own.known(p.seen, p.path):
		item.Summary = i18n.Tf("IPv6 已进入澜流，但无法确认出口 %s 是不是本机地址", p.seen)
		item.Detail = i18n.T("系统的 IPv6 路由指向澜流。本机网卡上没有公网 IPv6 地址，可能经过 NAT，无从对比；测试域名也可能按规则直连。")
	case ours && p.err == nil:
		item.Status = model.LeakOK
		item.Summary = i18n.Tf("IPv6 流量经过澜流，出口 %s", p.seen)
		item.Detail = i18n.Tf("系统的 IPv6 路由指向澜流，强制走 IPv6 的请求进入了内核，并从 %s 出去，这不是本机的地址。", p.seen)
	case ours && (reached || badCertificate(p.err)):
		item.Summary = i18n.T("IPv6 已由澜流接管，但没有取得出口地址")
		item.Detail = i18n.Tf("系统的 IPv6 路由指向澜流，应用的 IPv6 连接都会进入内核；但%s，无法确认它从哪里出去。", result)
	case ours:
		item.Status = model.LeakOK
		item.Summary = i18n.T("IPv6 已由澜流接管，本次没有连通")
		item.Detail = i18n.Tf("系统的 IPv6 路由指向澜流，应用的 IPv6 连接都会进入内核，不会绕过代理；本次经 IPv6 访问外网失败（%v），可能是澜流的 IPv6 设置已关闭，或节点不支持 IPv6。", shortErr(p.err))
	case !p.path.tun && reached && (own || p.path.v6 == routePlain):
		item.Status = model.LeakWarn
		item.Summary = i18n.T("本机可直接访问 IPv6")
		if p.seen.IsValid() {
			item.Summary = i18n.Tf("本机可直接访问 IPv6（%s）", p.seen)
		}
		switch {
		case p.path.other != "":
			item.Detail = i18n.Tf("支持 IPv6 的网站会被应用直接连接。另一个 TUN（%s）正在接管本机流量，但没有接管 IPv6；请先关闭它，再开启澜流的 TUN 后重新检测。", p.path.other)
		case p.sysProxy:
			item.Detail = i18n.T("系统代理模式下，浏览器等遵守系统代理的应用经代理访问，不受影响；不遵守系统代理的程序对支持 IPv6 的网站会直接连接。开启 TUN 模式可接管全部流量。")
		default:
			item.Detail = i18n.T("系统代理和 TUN 都未开启，应用直接连接。开启系统代理或 TUN 模式后再检查。")
		}
	case reached:
		item.Summary = i18n.T("无法确认 IPv6 流量是否经过澜流")
		item.Detail = i18n.Tf("本机能连通 IPv6，但读不到或无法确认系统的 IPv6 路由。%s。", result)
	case p.path.noV6(), !p.path.v6Known && unreachable(p.err):
		item.Status = model.LeakOK
		item.Summary = i18n.T("本机没有可用的公网 IPv6")
		item.Detail = i18n.T("没有 IPv6 连接，也就不存在 IPv6 流量绕过代理的问题。")
	case p.path.v6Iface != "":
		item.Summary = i18n.T("经 IPv6 访问外网失败，无法确认")
		item.Detail = i18n.Tf("本机经 %s 有 IPv6 默认路由，但%s。这不能说明本机没有 IPv6，请稍后重新检查。", p.path.v6Iface, result)
	default:
		item.Summary = i18n.T("经 IPv6 访问外网失败，无法确认")
		item.Detail = i18n.Tf("读不到或无法确认系统的 IPv6 路由，%s。这不能说明本机没有 IPv6，请稍后重新检查。", result)
	}
	return item
}

// unreachable reports whether the system refused a connection for want of a
// route.
func unreachable(err error) bool {
	var no syscall.Errno
	if runtime.GOOS == "windows" {
		return errors.As(err, &no) && (no == 10051 || no == 10065) // WSAENETUNREACH, WSAEHOSTUNREACH
	}
	return errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH)
}

// badCertificate reports whether the other end could not prove who it is, or
// spoke no TLS: something answered, and nobody knows what.
func badCertificate(err error) bool {
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	return errors.As(err, &cert) || errors.As(err, &record)
}

// ---- NAT64 / DNS64 ----

// nat64Host has IPv4 addresses only, 192.0.0.170 and 192.0.0.171: an IPv6
// address for it was made up by a DNS64 resolver, out of the network's NAT64
// prefix and one of the two (RFC 7050).
const nat64Host = "ipv4only.arpa"

// nat64Row says whether the network translates IPv4 for hosts that have IPv6
// only. While Lanflow answers the system's DNS (TUN takes port 53, or the
// system asks the core's listener), or another TUN does, the answer says
// nothing about the network.
func (s *Service) nat64Row(ctx context.Context, path leakPath, listen string, sysDNS []string) model.LeakRow {
	row := model.LeakRow{Label: "NAT64 / DNS64"}
	if path.other != "" {
		row.Value = i18n.T("由另一个 TUN 接管，未判断")
		return row
	}
	if path.tun || listen != "" && pointsAt(sysDNS, listen) {
		row.Value = i18n.T("由澜流接管，未判断")
		return row
	}
	answers, err := s.appDNS(ctx, "", nat64Host, "AAAA")
	row.Value = nat64Text(answers, err)
	return row
}

// nat64Text judges the answers for nat64Host.
func nat64Text(answers []string, err error) string {
	other := false
	for _, s := range answers {
		a, perr := netip.ParseAddr(strings.TrimSpace(s))
		if perr != nil || a.Unmap().Is4() {
			continue // the IPv4 address in IPv6 notation, from the system's own library
		}
		if p, ok := nat64Prefix(a); ok {
			return i18n.Tf("有，前缀 %s", p)
		}
		other = true
	}
	var none *net.DNSError
	var filtered *net.AddrError // only IPv4 answers, dropped by package net
	switch {
	case other:
		return i18n.T("无法判断：系统 DNS 返回了意外的地址")
	case err == nil, errors.As(err, &none) && none.IsNotFound, errors.As(err, &filtered):
		return i18n.T("没有发现")
	}
	return i18n.Tf("本次没有测到（%v）", shortErr(err))
}

// nat64Prefix finds one of nat64Host's addresses in a, at the places where a
// prefix of each allowed length puts it (RFC 6052 §2.2), and returns the
// prefix.
func nat64Prefix(a netip.Addr) (netip.Prefix, bool) {
	b := a.As16()
	for _, bits := range []int{96, 64, 56, 48, 40, 32} {
		var v4 [4]byte
		at := bits / 8
		for i := range v4 {
			if at == 8 {
				at++ // bits 64 to 71 are always zero
			}
			v4[i] = b[at]
			at++
		}
		if v4 == [4]byte{192, 0, 0, 170} || v4 == [4]byte{192, 0, 0, 171} {
			p, err := a.Prefix(bits)
			return p, err == nil
		}
	}
	return netip.Prefix{}, false
}

var directIPv6Transport = func() *http.Transport {
	c := netx.Direct(0)
	t, ok := c.Transport.(*http.Transport)
	if !ok {
		return nil
	}
	t = t.Clone()
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	t.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp6", addr)
	}
	return t
}()

// directIPv6Client is netx.Direct restricted to IPv6: it fails fast when
// the machine has no IPv6 route instead of falling back to IPv4.
func directIPv6Client(timeout time.Duration) *http.Client {
	if directIPv6Transport != nil {
		return &http.Client{Timeout: timeout, Transport: directIPv6Transport}
	}
	return netx.Direct(timeout)
}

// answeredError is an HTTP response without an address in it: whoever was
// asked can be reached.
type answeredError struct{ msg string }

func (e answeredError) Error() string { return e.msg }

func gotAnswer(err error) bool {
	var a answeredError
	return errors.As(err, &a)
}

// fetchTraceIP GETs the Cloudflare trace with client and returns the address
// in its ip= line.
func fetchTraceIP(ctx context.Context, client *http.Client, url string) (netip.Addr, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return netip.Addr{}, err
	}
	req.Header.Set("User-Agent", "Lanflow/0.1 leak-check")
	resp, err := client.Do(req)
	if err != nil {
		return netip.Addr{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return netip.Addr{}, answeredError{i18n.Tf("Cloudflare 返回 HTTP %d，没有取得地址", resp.StatusCode)}
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 64<<10))
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && strings.TrimSpace(k) == "ip" {
			if ip, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil {
				return ip.Unmap(), nil
			}
		}
	}
	return netip.Addr{}, answeredError{i18n.T("响应中没有 ip 字段，可能被中间设备劫持")}
}
