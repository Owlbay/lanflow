package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/sysdns"
	"lanflow/internal/platform/sysproxy"
)

// Sleep/wake and network changes (docs/design.md §9 「睡眠唤醒、网络切换」):
// after a wake or a network change the service checks that the core still
// answers and that the system proxy it set still points at it, re-reads the
// network information, looks the public IP up again and re-measures the
// main exit. Detection is portable and cheap: a ticker that notices a jump
// of the wall clock (the machine slept, or the process was paused) and a
// fingerprint of the network interfaces (stdlib, no commands) that must
// stay changed for two ticks before it counts, so DHCP churn is ignored.
// main.go additionally feeds the OS's own events in (Resumed,
// NetworkChanged); both paths meet in systemChanged, which debounces.

//
// Every recheck writes one line to the app log saying what triggered it
// (a wake, the OS's network event, a change of the interfaces), what
// actually changed (interfaces, DNS servers, the gateway or the default
// interface), what was repaired, and how long it took. Events that come
// within recheckDebounce of each other make one recheck (at most
// recheckMaxDelay after the first). A network event after which nothing
// changed — typically Lanflow's own system DNS, system proxy or TUN change,
// which the OS reports as a network change too — is skipped; changes that
// Lanflow itself made shortly before (selfNotes) do not count. A recheck
// that found nothing changed and did nothing is logged at debug level;
// changes, repairs and failures at info level or above. The core is only
// restarted when it has exited or does not answer.

const (
	watchInterval   = 5 * time.Second  // how often the watcher looks
	wakeGap         = 30 * time.Second // a tick this late (beyond the interval) means a wake
	recheckDebounce = 2 * time.Second  // wake and network change usually come together
	recheckMaxDelay = 10 * time.Second // a storm of events still gets a recheck this soon
	selfChangeQuiet = 30 * time.Second // how long a change Lanflow made explains a network event
	pingTimeout     = 5 * time.Second
	healTimeout     = 2 * time.Second // best-effort timeout for post-wake/net-change DNS flush and conn reset
)

// Trigger sources of a recheck.
const (
	srcWake       = "wake"       // the OS's resume event, or the clock jumped
	srcNetwork    = "network"    // the OS's network event (mygo Network.OnChanged)
	srcInterfaces = "interfaces" // sysWatcher saw the interfaces change
)

// Kinds of changes Lanflow makes itself (selfNotes).
const (
	selfDNS   = "system DNS"
	selfProxy = "system proxy"
	selfCore  = "core start/stop" // a TUN core adds and removes routes
)

// sysWatcher turns ticks into wake and network-change callbacks. It is
// not safe for concurrent use; the owner calls tick from one goroutine.
type sysWatcher struct {
	now         func() time.Time
	fingerprint func() string
	interval    time.Duration
	onWake      func(slept time.Duration)
	onNetChange func()

	last    time.Time
	fp      string
	pending string // a changed fingerprint waiting for its second tick
}

// tick looks at the clock and the network once.
func (w *sysWatcher) tick() {
	now := w.now()
	if gap := now.Sub(w.last); !w.last.IsZero() && gap > w.interval+wakeGap && w.onWake != nil {
		w.onWake(gap)
	}
	w.last = now

	fp := w.fingerprint()
	switch {
	case fp == w.fp:
		w.pending = ""
	case w.fp == "":
		w.fp = fp // first look
	case fp == w.pending:
		w.fp, w.pending = fp, ""
		if w.onNetChange != nil {
			w.onNetChange()
		}
	default:
		w.pending = fp
	}
}

// ifaceAddrs maps the interfaces that are up to their sorted addresses, so
// a new Wi-Fi network, a cable or a VPN shows as a change. Tunnel
// interfaces of the core itself (utun on macOS, wintun on Windows) come
// and go with the core and are left out.
func ifaceAddrs() map[string]string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(i.Name)
		if strings.HasPrefix(name, "utun") || strings.HasPrefix(name, "tun") || strings.Contains(name, "wintun") ||
			strings.HasPrefix(name, "mihomo") || strings.HasPrefix(name, "lanflow") || strings.HasPrefix(name, "meta") {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		var as []string
		for _, a := range addrs {
			as = append(as, a.String())
		}
		sort.Strings(as)
		out[i.Name] = strings.Join(as, ",")
	}
	return out
}

// ifaceFingerprint is ifaceAddrs as one comparable string.
func ifaceFingerprint() string { return fingerprintOf(ifaceAddrs()) }

func fingerprintOf(m map[string]string) string {
	parts := make([]string, 0, len(m))
	for name, as := range m {
		parts = append(parts, name+"="+as)
	}
	sort.Strings(parts)
	return strings.Join(parts, ";")
}

// netSnap is what a recheck compares: the interfaces, and from the network
// information the default interface, the gateway and the DNS servers.
type netSnap struct {
	at      time.Time
	ifaces  map[string]string
	iface   string // default interface, e.g. "Wi-Fi (en0)"
	gateway string
	dns     string // servers, comma-joined
}

// netChange is one difference between two snapshots.
type netChange struct {
	kind string // "interface", "route" or "dns"
	text string
	ipv4 bool // for kind == "interface": whether IPv4 addresses changed
}

// ipv4Changed reports whether the IPv4 addresses in two comma-joined address
// lists differ (ignoring IPv6-only changes such as link-local or temporary
// address churn).
func ipv4Changed(old, cur string) bool {
	return !slices.Equal(extractIPv4(old), extractIPv4(cur))
}

func extractIPv4(csv string) []string {
	if csv == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(csv, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if ip, _, err := net.ParseCIDR(part); err == nil {
			if ip.To4() != nil {
				out = append(out, part)
			}
			continue
		}
		if ip := net.ParseIP(part); ip != nil && ip.To4() != nil {
			out = append(out, part)
		}
	}
	sort.Strings(out)
	return out
}

// diffNet lists what changed from a to b.
func diffNet(a, b netSnap) []netChange {
	var out []netChange
	names := map[string]bool{}
	for n := range a.ifaces {
		names[n] = true
	}
	for n := range b.ifaces {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		old, had := a.ifaces[n]
		cur, has := b.ifaces[n]
		switch {
		case had && !has:
			out = append(out, netChange{kind: "interface", text: n + " down", ipv4: ipv4Changed(old, "")})
		case !had && has:
			out = append(out, netChange{kind: "interface", text: fmt.Sprintf("%s up (%s)", n, cur), ipv4: ipv4Changed("", cur)})
		case old != cur:
			out = append(out, netChange{kind: "interface", text: fmt.Sprintf("%s %s → %s", n, old, cur), ipv4: ipv4Changed(old, cur)})
		}
	}
	if a.iface != b.iface {
		out = append(out, netChange{kind: "route", text: fmt.Sprintf("default interface %q → %q", a.iface, b.iface)})
	}
	if a.gateway != b.gateway {
		out = append(out, netChange{kind: "route", text: fmt.Sprintf("gateway %q → %q", a.gateway, b.gateway)})
	}
	if a.dns != b.dns {
		out = append(out, netChange{kind: "dns", text: fmt.Sprintf("DNS %q → %q", a.dns, b.dns)})
	}
	return out
}

// watchState is the recheck bookkeeping of the Service.
type watchState struct {
	mu       sync.Mutex
	pending  []string  // trigger descriptions waiting for the debounce
	first    time.Time // when the first of them came
	base     netSnap   // the network as of the last recheck (zero: unknown)
	selfMu   sync.Mutex
	selfAt   map[string]time.Time // when Lanflow last changed each kind itself
	runMu    sync.Mutex           // one recheck at a time
	dnsMu    sync.Mutex           // serializes TUN system DNS sync/reconcile/release
	ifaceSrc func() map[string]string
	clock    func() time.Time // the Service's d.now, read at each call
}

// noteSelf records that Lanflow itself is changing kind now, so the
// network event the OS sends for it does not trigger a recheck.
func (w *watchState) noteSelf(kind string, now time.Time) {
	w.selfMu.Lock()
	if w.selfAt == nil {
		w.selfAt = map[string]time.Time{}
	}
	w.selfAt[kind] = now
	w.selfMu.Unlock()
}

// selfSince lists the kinds Lanflow changed after t (and within
// selfChangeQuiet of now).
func (w *watchState) selfSince(t, now time.Time) map[string]bool {
	w.selfMu.Lock()
	defer w.selfMu.Unlock()
	out := map[string]bool{}
	for k, at := range w.selfAt {
		if !at.Before(t.Add(-time.Second)) && now.Sub(at) < selfChangeQuiet {
			out[k] = true
		}
	}
	return out
}

func (s *Service) wakeWatch() {
	if s.watchWake == nil {
		return
	}
	select {
	case s.watchWake <- struct{}{}:
	default:
	}
}

func (s *Service) watchSleepInterval() time.Duration {
	bg := s.background.Load()
	if onAndroid() {
		if bg {
			return 5 * time.Minute
		}
		return time.Minute
	}
	if bg {
		return 6 * watchInterval
	}
	return watchInterval
}

// watchSystem runs the watcher until shutdown.
func (s *Service) watchSystem() {
	w := &sysWatcher{
		now:         s.d.now,
		fingerprint: ifaceFingerprint,
		interval:    watchInterval,
		onWake: func(slept time.Duration) {
			s.signalGeoAutoUpdate()
			s.systemChanged(srcWake, "clock jumped "+slept.Round(time.Second).String())
		},
		onNetChange: func() { s.systemChanged(srcInterfaces, "") },
	}
	w.tick()
	s.takeNetBaseline()
	lastTick := s.d.now()
	var ticks int
	for {
		sleep := s.watchSleepInterval()
		t := time.NewTimer(sleep)
		select {
		case <-s.rootCtx.Done():
			t.Stop()
			return
		case <-s.watchWake:
			t.Stop()
			continue
		case <-t.C:
			now := s.d.now()
			elapsed := now.Sub(lastTick)
			lastTick = now
			if elapsed > 0 {
				w.interval = elapsed
			} else {
				w.interval = sleep
			}
			w.tick()
			s.recheckStuckProxy()
			s.feat2Tick() // automatic WebDAV backup (feat2state.go)
			s.pruneHistory()
			ticks++
			if ticks%12 == 0 || onAndroid() {
				s.releaseIdleData(2 * time.Minute)
			}
		}
	}
}

// releaseIdleData frees the memory of the geo databases and network lists
// not used for maxIdle; they are read again when needed.
func (s *Service) releaseIdleData(maxIdle time.Duration) {
	if r, ok := s.d.loc.(interface{ ReleaseIdle(time.Duration) }); ok {
		r.ReleaseIdle(maxIdle)
	}
	s.lists.ReleaseIdle(maxIdle)
}

// Resumed tells the service the system woke up (main.go wires the OS event).
func (s *Service) Resumed() {
	s.signalGeoAutoUpdate()
	s.systemChanged(srcWake, "OS resume event")
	if s.d.android != nil {
		s.goBackground(s.refreshAndroidBattery)
		s.pushAndroidNotification(true)
		s.pushAndroidExternalState()
	}
}

// NetworkChanged tells the service the network connection changed.
func (s *Service) NetworkChanged() { s.systemChanged(srcNetwork, "OS network event") }

// systemChanged schedules one recheck shortly, however many events arrive:
// each event moves it recheckDebounce later, but never more than
// recheckMaxDelay after the first one. All the events are named in the log.
func (s *Service) systemChanged(source, detail string) {
	if s.rootCtx.Err() != nil {
		return
	}
	desc := source
	if detail != "" {
		desc += " (" + detail + ")"
	}
	now := s.d.now()
	s.nw.mu.Lock()
	if len(s.nw.pending) == 0 {
		s.nw.first = now
	}
	if !slices.Contains(s.nw.pending, desc) {
		s.nw.pending = append(s.nw.pending, desc)
	}
	delay := recheckDelay(s.nw.first, now)
	s.nw.mu.Unlock()

	s.recheckMu.Lock()
	defer s.recheckMu.Unlock()
	if s.recheckTimer != nil {
		s.recheckTimer.Stop()
	}
	s.recheckTimer = s.afterFunc(delay, s.runPendingRecheck)
}

// recheckDelay is how long after now the recheck runs when the first of
// the pending events came at first.
func recheckDelay(first, now time.Time) time.Duration {
	if left := recheckMaxDelay - now.Sub(first); left < recheckDebounce {
		return max(left, 0)
	}
	return recheckDebounce
}

// runPendingRecheck takes the events gathered by systemChanged and runs
// one recheck for them.
func (s *Service) runPendingRecheck() {
	s.nw.mu.Lock()
	triggers := s.nw.pending
	s.nw.pending = nil
	s.nw.mu.Unlock()
	if len(triggers) == 0 {
		return
	}
	s.recheckFor(triggers)
}

// snapNet reads the interfaces and the network information now.
func (s *Service) snapNet() (netSnap, model.NetInfo, error) {
	ctx, cancel := s.svcCtx(5 * time.Second)
	info, err := s.d.netinfo(ctx)
	cancel()
	src := s.nw.ifaceSrc
	if src == nil {
		src = ifaceAddrs
	}
	return netSnap{at: s.d.now(), ifaces: src(), iface: info.Interface, gateway: info.Gateway, dns: strings.Join(info.DNS, ",")}, info, err
}

// takeNetBaseline records the network as it is, for the next recheck to
// compare with.
func (s *Service) takeNetBaseline() {
	snap, _, err := s.snapNet()
	if err != nil {
		return
	}
	s.nw.mu.Lock()
	s.nw.base = snap
	s.nw.mu.Unlock()
}

// recheckResult is what a recheck did, for its log line.
type recheckResult struct {
	actions []string // repairs made
	healed  []string // proactive wake/net-change self-healing (DNS flush, stale conn reset)
	failed  []string // what went wrong
	warned  []string // problems reported to the user
}

// recheckFor is the recheck after the events in triggers.
func (s *Service) recheckFor(triggers []string) {
	s.nw.runMu.Lock()
	defer s.nw.runMu.Unlock()
	start := time.Now()
	wake := false
	for _, t := range triggers {
		wake = wake || strings.HasPrefix(t, srcWake)
	}

	snap, info, infoErr := s.snapNet()
	s.nw.mu.Lock()
	base := s.nw.base
	if infoErr == nil {
		s.nw.base = snap
	}
	s.nw.mu.Unlock()

	var changes []netChange
	var changeTexts, own []string
	known := !base.at.IsZero()
	if known && infoErr == nil {
		self := s.nw.selfSince(base.at, snap.at)
		for _, c := range diffNet(base, snap) {
			switch {
			case c.kind == "dns" && self[selfDNS], c.kind == "route" && self[selfCore]:
				own = append(own, c.text)
			default:
				changes = append(changes, c)
				changeTexts = append(changeTexts, c.text)
			}
		}
	}
	trig := strings.Join(triggers, ", ")

	// Nothing changed after a network event: the OS reported Lanflow's own
	// DNS, proxy or TUN change, or a change that came and went.
	if known && infoErr == nil && !wake && len(changes) == 0 {
		why := "no change in interfaces, DNS or routes"
		if self := s.nw.selfSince(base.at, snap.at); len(self) > 0 {
			why += " besides Lanflow's own changes (" + strings.Join(sortedKeys(self), ", ") + ")"
		}
		s.alog.Debugf("network recheck skipped after %s: %s (%s)", trig, why, time.Since(start).Round(time.Millisecond))
		if s.wifiUntold() {
			s.wifiCheck() // Windows connects some time after the address is there
		}
		return
	}

	s.endProbeRunsFor(endedByNetwork) // the network may lead elsewhere now
	s.forgetDirect()
	netChanged := !known || len(changes) > 0 || infoErr != nil
	if netChanged {
		s.forgetYou() // recheckWith looks it up again
	}
	res := s.recheckWithFlush(info, infoErr, netChanged, wake, changes, !known && infoErr == nil)

	var b strings.Builder
	fmt.Fprintf(&b, "network recheck after %s", trig)
	switch {
	case !known:
		b.WriteString("; changes: unknown (no earlier snapshot)")
	case infoErr != nil:
		fmt.Fprintf(&b, "; network information unavailable: %v", infoErr)
	case len(changeTexts) > 0:
		b.WriteString("; changed: " + strings.Join(changeTexts, "; "))
	default:
		b.WriteString("; nothing changed")
	}
	if len(own) > 0 {
		b.WriteString("; Lanflow's own: " + strings.Join(own, "; "))
	}
	if len(res.actions) > 0 {
		b.WriteString("; repaired: " + strings.Join(res.actions, "; "))
	} else {
		b.WriteString("; no repair needed")
	}
	if len(res.healed) > 0 {
		b.WriteString("; healed: " + strings.Join(res.healed, "; "))
	}
	if len(res.warned) > 0 {
		b.WriteString("; reported: " + strings.Join(res.warned, "; "))
	}
	if len(res.failed) > 0 {
		b.WriteString("; failed: " + strings.Join(res.failed, "; "))
	}
	fmt.Fprintf(&b, " (%s)", time.Since(start).Round(time.Millisecond))
	switch {
	case len(res.failed) > 0:
		s.alog.Errorf("%s", b.String())
	case len(res.warned) > 0:
		s.alog.Warnf("%s", b.String())
	case len(res.actions) > 0 || len(changes) > 0 || !known || infoErr != nil:
		s.alog.Infof("%s", b.String())
	default:
		s.alog.Debugf("%s", b.String())
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// recheck is a full recheck (network information re-read, public IP and
// main exit looked up again) without the log line; tests call it.
func (s *Service) recheck() {
	ctx, cancel := s.svcCtx(5 * time.Second)
	info, err := s.d.netinfo(ctx)
	cancel()
	s.recheckWith(info, err, true, false, nil)
}

// loseProxy lets go of the system proxy, which no longer points at Lanflow.
// opMu must be held.
func (s *Service) loseProxy(m proxyMarker, port int) {
	s.mu.Lock()
	s.state.weSetProxy = false
	s.state.st.SystemProxy = false
	s.mu.Unlock()
	s.abandonProxy(m, port)
	s.Settle(UntilProxyFree)
	s.em.emit(TopicStatus)
}

// recheckRecovery stops asking about the system proxy a previous run left
// once it is known to be gone. opMu must be held.
func (s *Service) recheckRecovery() {
	if _, left, err := s.leftoverProxy(); left || err != nil {
		return
	}
	s.mu.Lock()
	asking := s.state.st.PendingRecovery
	s.state.st.PendingRecovery = false
	s.mu.Unlock()
	if asking {
		s.em.emit(TopicStatus)
		s.Settle(UntilRecovered)
	}
}

// recheckStuckProxy looks, while the user is told that the system proxy could
// not be turned off, whether it was in the system's settings, which no event
// says; and again for what a previous run left, where that could not be read
// (leftoverProxy). It runs on every tick: as long as the proxy points at
// Lanflow, or cannot be read, everything stays as it is.
func (s *Service) recheckStuckProxy() {
	_, stuck := s.standing(EvConnStuck)
	s.mu.Lock()
	unread := s.state.leftoverUnread
	s.mu.Unlock()
	if !stuck && !unread {
		return
	}
	if l, err := s.lookAtProxy(); err != nil || l.ours && !unread {
		return
	}
	// Something is to be done: nobody may turn the proxy on or off meanwhile.
	// Whoever has the lock may be about to; the next tick looks again.
	if !s.opMu.TryLock() {
		return
	}
	defer s.opMu.Unlock()
	l, err := s.lookAtProxy()
	if err != nil || s.rootCtx.Err() != nil {
		return
	}
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	owned := s.state.weSetProxy
	unread = s.state.leftoverUnread
	s.state.leftoverUnread = false
	s.mu.Unlock()
	switch {
	case l.ours && (owned || !unread || !l.marked): // unmarked: not known to be ours
	case l.ours && running: // the core was taken over, and the proxy with it
		if err := s.claimLeftoverLocked(l); err != nil {
			s.alog.Warnf("point the system proxy the previous run left at the running core: %v; trying again", err)
			s.mu.Lock()
			s.state.leftoverUnread = true
			s.mu.Unlock()
		}
	case l.ours:
		s.detectRecovery()
	case owned && running: // recheckWith's
	case owned:
		s.loseProxy(l.marker, l.port)
	default:
		s.recheckRecovery()
		s.Settle(UntilProxyFree)
	}
}

// claimLeftoverLocked takes over the system proxy a previous run left, l, for
// the core that runs now; the core may listen on another port than the one
// the proxy points at. opMu must be held.
func (s *Service) claimLeftoverLocked(l proxyLook) error {
	s.mu.Lock()
	port := s.state.settings.MixedPort
	s.mu.Unlock()
	if l.marker.PAC == "" && l.port != port {
		if err := s.applySystemProxy(); err != nil {
			return err
		}
	}
	return s.reclaimProxyLocked()
}

// recheckProxy is recheckWith's look at the system proxy: is what we set, or
// what a previous run left, still there? It takes opMu, as SetSystemProxy
// does: a proxy turned on between the look and what follows from it would be
// taken for one that is gone, and nobody would turn it off again.
func (s *Service) recheckProxy(res *recheckResult) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	ours := s.state.weSetProxy
	asking := s.state.st.PendingRecovery
	s.mu.Unlock()
	if asking {
		s.recheckRecovery()
	}
	if !ours {
		return
	}
	// If another app pointed the system proxy elsewhere (Enabled or PAC set),
	// respect the foreign change and drop ownership. If the proxy was simply
	// cleared/absent (e.g. macOS switching Wi-Fi or active network service),
	// re-apply Lanflow's system proxy while the core is still running.
	l, err := s.lookAtProxy()
	switch {
	case err != nil || l.ours:
	case running && !l.cur.Enabled && l.cur.PACURL == "":
		if err := s.applySystemProxy(); err == nil {
			res.actions = append(res.actions, "system proxy re-applied after network change")
		} else {
			res.failed = append(res.failed, "system proxy re-apply failed: "+err.Error())
		}
	case running:
		s.loseProxy(l.marker, l.port)
		s.Raise(NewNotice(EvProxyLost, i18n.T("系统代理被其他程序改掉了"), i18n.T("应用的流量不再经过 Lanflow。")))
		res.warned = append(res.warned, "system proxy changed by another app")
	default: // no traffic to miss, and mostly the user, who was told to
		s.loseProxy(l.marker, l.port)
		res.actions = append(res.actions, "system proxy no longer points at the stopped core")
	}
}

// recheckWith is the work after a wake or a network change: info is the
// network information just read (infoErr its error). It runs off the UI
// thread and never holds mu across I/O. With netChanged the public IP and
// the main exit are looked up again; the core is restarted only when it
// has exited or does not answer.
func (s *Service) recheckWith(info model.NetInfo, infoErr error, netChanged, wake bool, changes []netChange) recheckResult {
	return s.recheckWithFlush(info, infoErr, netChanged, wake, changes, false)
}

func (s *Service) recheckWithFlush(info model.NetInfo, infoErr error, netChanged, wake bool, changes []netChange, flushDNS bool) recheckResult {
	var res recheckResult
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	ours := s.state.weSetProxy
	asking := s.state.st.PendingRecovery
	s.mu.Unlock()

	// 1. The core: gone while asleep, or alive but not answering.
	restarted := false
	if running {
		switch {
		case !s.d.mgr.Running():
			s.handleCrash(errors.New(i18n.T("系统唤醒后发现内核已退出")))
			if s.Status().Core == model.CoreRunning {
				restarted = true
				res.actions = append(res.actions, "core had exited, restarted")
			} else {
				res.failed = append(res.failed, "core had exited and is not running")
			}
		case s.corePings(), !s.running(): // or the user turned it off meanwhile
		default:
			s.noteInterruption()
			s.tellRestarting()
			err := s.restartCore(false)
			switch {
			case err != nil && s.d.vpnUp != nil && s.mayBeUp(err): // the system will say when it is down
				s.Settle(UntilReconnected)
				s.opMu.Lock()
				s.tellOnceDownLocked(err)
				s.opMu.Unlock()
				res.failed = append(res.failed, "core did not answer; restart failed: "+err.Error())
			case err != nil:
				g := coreGone{ours: ours}
				s.mu.Lock()
				if s.state.weSetProxy {
					g.proxyErr = err // it says of the proxy as well
				}
				s.mu.Unlock()
				s.tellConnDown(i18n.T("唤醒后内核没有响应，重新启动失败。"), err, g)
				res.failed = append(res.failed, "core did not answer; restart failed: "+err.Error())
			case s.running() && s.stopping.Load() == 0:
				restarted = true
				s.tellRecovered()
				res.actions = append(res.actions, "core did not answer, restarted")
			default: // cancelled, or turned off, which may have come before the restart
				s.Settle(UntilReconnected)
			}
		}
	}

	// Step 1 may have changed what the next ones read.
	s.mu.Lock()
	running = s.state.st.Core == model.CoreRunning
	runningTUN := s.state.runningTUN
	tunSetDNS := s.state.settings.TUNSetDNS
	s.mu.Unlock()

	// 2. Reconcile TUN system DNS for newly active or reset network services
	// (e.g. plugging in Ethernet or switching Wi-Fi while TUN is active).
	if (netChanged || wake) && running && runningTUN && tunSetDNS {
		repaired, err := s.reconcileDNS()
		if err != nil {
			res.failed = append(res.failed, "system DNS reconcile failed: "+err.Error())
		} else if repaired {
			res.actions = append(res.actions, "system DNS reconciled for active interfaces")
		}
	}

	// 3. Proactive self-healing when the core stayed running (skip if step 1
	// restarted it, since a fresh core already has empty DNS cache and no
	// stale connections). Never call FlushFakeIPCache automatically, as
	// flushing Fake-IP breaks apps holding OS-cached Fake-IP addresses.
	if running && !restarted && s.d.ctrl != nil {
		wantFlushDNS := wake || flushDNS
		wantCloseConns := wake
		for _, c := range changes {
			switch c.kind {
			case "dns":
				wantFlushDNS = true
			case "route":
				wantFlushDNS = true
				wantCloseConns = true
			case "interface":
				wantFlushDNS = true
				if c.ipv4 {
					wantCloseConns = true
				}
			}
		}
		if wantFlushDNS {
			ctx, cancel := s.svcCtx(healTimeout)
			err := s.d.ctrl.FlushDNSCache(ctx)
			cancel()
			if err != nil {
				s.alog.Debugf("network recheck: flush DNS cache failed: %v", err)
			} else {
				res.healed = append(res.healed, "flushed DNS cache")
			}
		}
		if wantCloseConns {
			ctx, cancel := s.svcCtx(healTimeout)
			err := s.d.ctrl.CloseAllConnections(ctx)
			cancel()
			if err != nil {
				s.alog.Debugf("network recheck: close stale connections failed: %v", err)
			} else {
				res.healed = append(res.healed, "closed stale connections")
				s.endProbeRunsFor(endedByNetwork) // those that began since: their requests were cut
			}
		}
	}

	// 4. The system proxy. Not before the steps above: it waits for whoever
	// starts or stops the core.
	s.mu.Lock()
	look := s.state.weSetProxy || asking
	s.mu.Unlock()
	if look {
		s.recheckProxy(&res)
	}

	// 5. Network information; after a change also the public IP and the
	// main exit.
	s.storeNetInfo(info, infoErr)
	s.wifiCheck() // a new Wi-Fi network may name another subscription (wifi.go)
	if netChanged {
		s.refreshYou()
		s.rebuildRoutes()
		s.scheduleMainProbe()
	}
	if (netChanged || wake) && running {
		s.scheduleAutoDelayCheck("network")
	}
	return res
}

// corePings reports whether the controller answers, trying twice.
func (s *Service) corePings() bool {
	for i := 0; i < 2; i++ {
		ctx, cancel := s.svcCtx(pingTimeout)
		_, err := s.d.ctrl.Version(ctx)
		cancel()
		if err == nil {
			return true
		}
		if s.rootCtx.Err() != nil {
			return true // shutting down: nothing to restart
		}
		select {
		case <-s.rootCtx.Done():
			return true
		case <-time.After(time.Second):
		}
	}
	return false
}

// Wrappers that note Lanflow's own changes of the system DNS, the system
// proxy and the core (whose TUN changes routes) for watchState.selfSince.

type notingSysProxy struct {
	sysProxy
	note func(kind string)
}

func (p notingSysProxy) Set(host string, port int, bypass []string) error {
	p.note(selfProxy)
	return p.sysProxy.Set(host, port, bypass)
}
func (p notingSysProxy) Clear() error { p.note(selfProxy); return p.sysProxy.Clear() }
func (p notingSysProxy) SetPAC(url string) error {
	p.note(selfProxy)
	return p.sysProxy.SetPAC(url)
}
func (p notingSysProxy) Restore(saved sysproxy.Saved) error {
	p.note(selfProxy)
	return p.sysProxy.Restore(saved)
}

// ReleaseDialUp forwards to the wrapped system proxy when it has the call
// (dialUpReleaser, switches.go).
func (p notingSysProxy) ReleaseDialUp(saved sysproxy.Saved, host string, port int, pac string) error {
	r, ok := p.sysProxy.(dialUpReleaser)
	if !ok {
		return nil
	}
	p.note(selfProxy)
	return r.ReleaseDialUp(saved, host, port, pac)
}

type notingSysDNS struct {
	sysDNS
	note func(kind string)
}

func (d notingSysDNS) Set(saved sysdns.Saved, servers []string) error {
	d.note(selfDNS)
	defer d.note(selfDNS)
	return d.sysDNS.Set(saved, servers)
}
func (d notingSysDNS) Restore(saved sysdns.Saved, ours []string) error {
	d.note(selfDNS)
	defer d.note(selfDNS)
	return d.sysDNS.Restore(saved, ours)
}

// notingSysDNS runs fn while marking selfDNS before and after so any OS
// network-change notification triggered by Lanflow's own DNS repair is
// attributed to Lanflow instead of looping rechecks.
func (s *Service) notingSysDNS(fn func() error) error {
	note := func() {
		if s.nw == nil {
			return
		}
		now := time.Now()
		if s.d.now != nil {
			now = s.d.now()
		}
		s.nw.noteSelf(selfDNS, now)
	}
	note()
	defer note()
	return fn()
}

type notingManager struct {
	coreManager
	note func(kind string)
}

func (m notingManager) Start(ctx context.Context, spec core.Spec) error {
	m.note(selfCore)
	defer m.note(selfCore) // the TUN routes appear once it runs
	return m.coreManager.Start(ctx, spec)
}
func (m notingManager) Stop(ctx context.Context) error {
	m.note(selfCore)
	defer m.note(selfCore)
	return m.coreManager.Stop(ctx)
}

// noteSelfChanges wraps d so Lanflow's own system changes are noted in w.
func noteSelfChanges(d *deps, w *watchState) {
	note := func(kind string) {
		now := time.Now()
		if w.clock != nil {
			now = w.clock()
		}
		w.noteSelf(kind, now)
	}
	if d.sys != nil {
		d.sys = notingSysProxy{d.sys, note}
	}
	if d.dns != nil {
		d.dns = notingSysDNS{d.dns, note}
	}
	if d.mgr != nil {
		d.mgr = notingManager{d.mgr, note}
	}
}
