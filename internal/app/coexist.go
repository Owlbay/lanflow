package app

import (
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/sysdns"
	"lanflow/internal/profile"
)

// aTrust 兼容 (Sangfor aTrust running beside Lanflow). aTrust is a
// split-tunnel VPN: it routes the intranet ranges into its own utun and
// answers the intranet domains with its own resolver. Lanflow's TUN would
// take those packets first, its fake-ip DNS would hand out fake addresses
// for intranet names, and the subscription's MATCH rule would send intranet
// requests to a remote node. While aTrust runs (and the setting is on), or
// always when the user's lists say so, the composed config therefore:
//   - keeps the intranet ranges out of the TUN (tun.route-exclude-address),
//     except ranges holding a DNS server, which stay in the TUN so the DNS
//     hijack keeps working, and go DIRECT only;
//   - excludes aTrust's own gateways, so a core restart never cuts its tunnel;
//   - sends aTrust's processes, the intranet ranges and domains DIRECT,
//   - never gives intranet / direct names a fake IP (dns.fake-ip-filter),
//     never sniffs them, and resolves them with the company / public DNS
//     (dns.nameserver-policy),
//   - falls back to plain UDP public DNS while aTrust runs (its tunnel
//     tends to cut DoH/DoT),
//   - moves fake-ip / the TUN address off a range aTrust uses,
//
// and the system proxy bypasses the intranet. The automatic system DNS
// stays: it changes the network services' DNS only. Detection is repeated
// by the system watcher, so connecting or disconnecting aTrust re-applies
// all of it; changing the lists in the settings does too.

const coexistInterval = 10 * time.Second

// publicDNS are the plain-UDP public resolvers that still answer while
// aTrust is connected (the ones the TUN mode already points the system
// at); they resolve the direct domains and back the nameservers up.
var publicDNS = sysdns.TUNServers

// ownTUNRanges are the addresses Lanflow's TUN may carry (profile's
// candidates), so its own utun is never taken for aTrust's.
var ownTUNRanges = []netip.Prefix{
	netip.MustParsePrefix("198.18.0.0/30"), netip.MustParsePrefix("172.19.0.0/30"),
	netip.MustParsePrefix("28.255.0.0/30"), netip.MustParsePrefix("11.255.0.0/30"),
}

// isOwnTUN reports whether iface is Lanflow's TUN: the fixed device name
// first, else (an older core that ignored the name) one of its addresses.
func isOwnTUN(iface string) bool {
	if iface == profile.TUNDevice || strings.EqualFold(iface, profile.WindowsTUNDevice) || strings.EqualFold(iface, profile.LinuxTUNDevice) {
		return true
	}
	i, err := net.InterfaceByName(iface)
	if err != nil {
		return false
	}
	addrs, _ := i.Addrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(ipn.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		if slices.ContainsFunc(ownTUNRanges, func(p netip.Prefix) bool { return p.Contains(ip) }) {
			return true
		}
	}
	return false
}

// detectCoexist looks for aTrust (when the setting is on) and stores the
// result; it reports whether anything changed. Never call with mu held.
func (s *Service) detectCoexist() bool {
	return s.storeCoexist(s.scanCoexist())
}

// scanCoexist looks for aTrust when the setting is on (the zero Info
// otherwise). It runs the detector, which may take seconds, and touches no
// state: the poller calls it without opMu. Never call with mu held.
func (s *Service) scanCoexist() atrust.Info {
	s.mu.Lock()
	on := s.state.settings.ATrustCompat
	detect := s.d.vpnDetect
	s.mu.Unlock()
	var info atrust.Info
	if on && detect != nil && s.rootCtx.Err() == nil {
		ctx, cancel := s.svcCtx(8 * time.Second)
		info = detect(ctx, s.tailscaleOwn())
		cancel()
	}
	return info
}

// storeCoexist records a detection result and tells the user when aTrust
// came or went; it reports whether anything changed. A result found while
// the setting was on is dropped when it has been turned off since. Never
// call with mu held.
func (s *Service) storeCoexist(info atrust.Info) bool {
	ran := s.ranLayers()
	s.mu.Lock()
	on := s.state.settings.ATrustCompat
	if !on {
		info = atrust.Info{}
	}
	prev := s.state.coexist
	if info.Key() == prev.Key() {
		s.mu.Unlock()
		return false
	}
	s.state.coexist = info
	was := s.state.st.ATrust.Applied
	is := s.setCoexistStatusLocked(info, s.coexistLocked(), ran)
	s.mu.Unlock()
	if info.Running() {
		s.alog.Infof("aTrust: processes %v, interfaces %v, ranges %v, domains %v, DNS %v, gateways %v", info.Processes, info.Ifaces, info.CIDRs, info.Domains, info.DNS, info.Gateways)
	} else {
		s.alog.Infof("aTrust: not running (compatibility setting %s)", onOff(on))
	}
	s.em.emit(TopicStatus)
	switch {
	case !is: // for want of the keychain the core runs what it ran before
	case info.Running() && !prev.Running():
		s.Raise(NewNotice(EvCoexist, i18n.T("检测到 aTrust，已启用兼容模式"), ""))
	case !info.Running() && prev.Running() && on && was:
		s.Raise(NewNotice(EvCoexist, i18n.T("aTrust 已退出，兼容模式已关闭"), ""))
	}
	return true
}

// setCoexistStatusLocked stores Status.ATrust for a detection result and the
// layer built from it, and reports whether the core has that layer, or comes to
// (ranLayers): only then it is applied. Call with mu held.
func (s *Service) setCoexistStatusLocked(i atrust.Info, co profile.Coexist, ran runLayers) bool {
	has := ran.has(layerCoexist, layersOf(co, profile.Tailscale{}))
	st := coexistStatus(i, co)
	st.Applied = st.Applied && has
	s.state.st.ATrust = st
	return has
}

// layersLocked returns what puts the detected state of both layers, and what
// Status says of them, back to what they are now: for settings that are taken
// back. What the log of the built-in Tailscale node, which ran on, has told
// meanwhile stays. Call with mu held, and what it returns without.
func (s *Service) layersLocked() (putBack func()) {
	co, ts := s.state.coexist, s.state.tailscale
	coStatus, tsStatus := s.state.st.ATrust, s.state.st.Tailscale
	return func() {
		s.mu.Lock()
		s.state.coexist, s.state.tailscale = co, ts
		if b := s.state.st.Tailscale.Builtin; b.Hostname != "" && b.Hostname == tsStatus.Builtin.Hostname {
			tsStatus.Builtin = b // else those settings began it anew (builtinStatus)
		}
		s.state.st.ATrust, s.state.st.Tailscale = coStatus, tsStatus
		s.mu.Unlock()
		s.em.emit(TopicStatus)
	}
}

// coexistAfterConfig runs after every start and reload, which may be the first
// with a layer that had to wait.
func (s *Service) coexistAfterConfig() {
	ran := s.ranLayers()
	s.mu.Lock()
	was := s.state.st.ATrust.Applied
	s.setCoexistStatusLocked(s.state.coexist, s.coexistLocked(), ran)
	changed := s.state.st.ATrust.Applied != was
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicStatus)
	}
}

// coexistStatus is the Status.ATrust for a detection result and the layer
// built from it.
func coexistStatus(i atrust.Info, co profile.Coexist) model.ATrustState {
	return model.ATrustState{
		Running: i.Running(), Processes: i.Processes, Interfaces: i.Ifaces,
		CIDRs: i.CIDRs, Domains: i.Domains, DNS: i.DNS, Gateways: i.Gateways,
		Applied: !coexistEmpty(co),
	}
}

func coexistEmpty(co profile.Coexist) bool {
	return reflect.DeepEqual(co, profile.Coexist{})
}

// coexistApplies reports whether the coexistence layer is wanted: the
// setting is on and aTrust runs, or the user's lists apply always.
func coexistApplies(i atrust.Info, set model.Settings) bool {
	return set.ATrustCompat && (i.Running() || (set.ATrust.Always && !set.ATrust.Empty()))
}

// coexistInput builds the composer's layer from the detection result, the
// user's lists (Settings.ATrust) and the DNS servers in use: sysDNS are the
// system's current servers. The zero value means no layer.
//
// A detected range that holds a DNS server (the system's, aTrust's own or
// a configured company server) is never kept out of the TUN: the TUN's
// DNS hijack would miss the queries sent to it and every name would be
// resolved behind the core's back. Such ranges only go DIRECT.
func coexistInput(i atrust.Info, set model.Settings, sysDNS []string) profile.Coexist {
	if !coexistApplies(i, set) {
		return profile.Coexist{}
	}
	cfg := set.ATrust
	var dnsAddrs []netip.Addr
	for _, lst := range [][]string{sysDNS, i.DNS, cfg.CorpDNS} {
		for _, s := range lst {
			if a, err := netip.ParseAddr(s); err == nil {
				dnsAddrs = append(dnsAddrs, a.Unmap())
			}
		}
	}
	holdsDNS := func(cidr string) bool {
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			if a, err := netip.ParseAddr(cidr); err == nil {
				p = netip.PrefixFrom(a, a.BitLen())
			} else {
				return false
			}
		}
		return slices.ContainsFunc(dnsAddrs, p.Contains)
	}
	var co profile.Coexist
	add := func(dst *[]string, vs ...string) {
		for _, v := range vs {
			if v != "" && !slices.Contains(*dst, v) {
				*dst = append(*dst, v)
			}
		}
	}
	if i.Running() {
		add(&co.Processes, i.Processes...)
		for _, c := range i.CIDRs {
			if holdsDNS(c) {
				add(&co.DirectCIDRs, c)
			} else {
				add(&co.ExcludeCIDRs, c)
			}
		}
		for _, g := range i.Gateways {
			if a, err := netip.ParseAddr(g); err == nil {
				add(&co.ExcludeCIDRs, netip.PrefixFrom(a, a.BitLen()).String())
			}
		}
		add(&co.CorpDomains, i.Domains...)
		co.UDPFallback = true
	}
	add(&co.ExcludeCIDRs, cfg.ExcludeCIDRs...)
	for _, c := range cfg.DirectCIDRs {
		if !slices.Contains(co.ExcludeCIDRs, c) {
			add(&co.DirectCIDRs, c)
		}
	}
	add(&co.CorpDomains, cfg.CorpDomains...)
	for _, d := range cfg.DirectDomains {
		if !slices.Contains(co.CorpDomains, d) {
			add(&co.DirectDomains, d)
		}
	}
	add(&co.CorpDNS, cfg.CorpDNS...)
	if len(co.CorpDNS) == 0 { // the detected servers answer aTrust's own domains
		add(&co.CorpDNS, i.DNS...)
	}
	co.PublicDNS = append([]string(nil), publicDNS...)
	return co
}

// coexistBypass extends the system proxy bypass list with everything the
// layer sends DIRECT: the domains and the ranges.
func coexistBypass(base []string, co profile.Coexist) []string {
	out := append([]string(nil), base...)
	add := func(v string) {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	for _, d := range co.CorpDomains {
		add(d)
		add("*." + d)
	}
	for _, d := range co.DirectDomains {
		add(d)
		add("*." + d)
	}
	for _, c := range co.ExcludeCIDRs {
		add(c)
	}
	for _, c := range co.DirectCIDRs {
		add(c)
	}
	return out
}

// coexistLocked is the layer for the current state. Call with mu held.
func (s *Service) coexistLocked() profile.Coexist {
	return coexistInput(s.state.coexist, s.state.settings, s.state.net.DNS)
}

// bypassLocked is the system proxy bypass list in effect now. Call with mu held.
func (s *Service) bypassLocked() []string {
	return tailscaleBypass(coexistBypass(s.state.settings.Bypass, s.coexistLocked()), s.tailscaleLocked())
}

// coexistSettingsChanged reports whether going from old to in (already
// stored) changes the layer, and refreshes Status.ATrust when it does. So does
// going to another layer than the core has while that waits for the keychain:
// the one it has may be of an aTrust that has gone since. Never call with mu
// held.
func (s *Service) coexistSettingsChanged(old, in model.Settings) bool {
	if reflect.DeepEqual(old.ATrust, in.ATrust) && old.ATrustCompat == in.ATrustCompat {
		return false
	}
	ran := s.ranLayers()
	s.mu.Lock()
	info, sysDNS := s.state.coexist, s.state.net.DNS
	before, after := coexistInput(info, old, sysDNS), coexistInput(info, in, sysDNS)
	if reflect.DeepEqual(before, after) {
		s.mu.Unlock()
		return !ran.has(layerCoexist, layersOf(after, profile.Tailscale{}))
	}
	s.setCoexistStatusLocked(info, after, ran)
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	return true
}

// recheckCoexist detects aTrust again and, when that changed, re-applies the
// config, the system proxy bypass and the system DNS. The detection (an
// external probe of up to 8 s) runs without opMu, so a start, stop or
// subscription switch never waits for it; opMu is only taken when the
// result differs from the stored one.
func (s *Service) recheckCoexist() {
	info := s.scanCoexist()
	s.mu.Lock()
	same := info.Key() == s.state.coexist.Key()
	s.mu.Unlock()
	if same {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.rootCtx.Err() != nil {
		return
	}
	if s.storeCoexist(info) {
		s.reapplyLayers(i18n.T("aTrust 兼容设置没有生效"))
	}
}

// reapplyLayers re-applies everything the coexistence layers (aTrust,
// Tailscale) touch; failTitle names a failed reload. Call with opMu held.
func (s *Service) reapplyLayers(failTitle string) {
	if s.running() {
		if err := s.reloadLocked(); err != nil && !heldBack(err) { // the last config has to do
			n := NewNotice(EvApplyLayer, failTitle, "").Because(err)
			if n.Detail == "" {
				n.Detail = i18n.T("仍在使用上次的配置。")
			}
			s.raiseTried(n)
		}
	}
	s.mu.Lock()
	ours := s.state.weSetProxy
	s.mu.Unlock()
	if ours {
		// applySystemProxy knows the PAC mode: the PAC file takes the new
		// bypass list by itself and the marker keeps saying what was set,
		// where a plain Set would replace the PAC URL behind the marker.
		if err := s.applySystemProxy(); err != nil {
			s.raiseTried(NewNotice(EvProxyBypass, i18n.T("系统代理例外没有更新"), "").Because(err))
		}
	}
	s.syncDNS()
}

// coexistTicksHidden is how many ticks of the poll make one detection while
// the window is out of sight (SetBackground): every 30 s instead of 10 s.
const coexistTicksHidden = 3

// watchCoexist polls for aTrust until shutdown.
func (s *Service) watchCoexist() {
	s.recheckCoexist()
	t := time.NewTicker(coexistInterval)
	defer t.Stop()
	ticks := 0
	for {
		select {
		case <-s.rootCtx.Done():
			return
		case <-t.C:
			ticks++
			if s.background.Load() && ticks%coexistTicksHidden != 0 {
				continue
			}
			s.recheckCoexist()
		}
	}
}
