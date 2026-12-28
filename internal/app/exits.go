package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// probeGate is a 1-slot semaphore supporting Lock, Unlock, TryLock, and
// context-cancellable acquisition without polling timers.
type probeGate struct {
	ch chan struct{}
}

func newProbeGate() probeGate { return probeGate{ch: make(chan struct{}, 1)} }

func (g probeGate) Lock() { g.ch <- struct{}{} }

func (g probeGate) Unlock() { <-g.ch }

func (g probeGate) TryLock() bool {
	select {
	case g.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g probeGate) LockContext(ctx context.Context) bool {
	select {
	case g.ch <- struct{}{}:
		return true
	default:
	}
	select {
	case g.ch <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

const (
	probeDebounce = 3 * time.Second
	probeTimeout  = 20 * time.Second
)

// routeStat summarises the connections of one first-level group.
type routeStat struct {
	speed  int64
	count  int
	newest model.Connection
	hasNew bool
}

// buildRoutes groups the active connections by first-level group (the
// outermost chain entry), resolves each group to its final node and attaches
// the known exit info. The main group is always first.
func buildRoutes(conns []model.Connection, snap model.ProxySnapshot, mode model.Mode, exits map[string]model.ExitInfo) []model.ExitRoute {
	if mode == model.ModeDirect {
		return nil
	}
	main := snap.MainGroup
	if mode == model.ModeGlobal {
		main = "GLOBAL"
	}
	if main == "" {
		return nil
	}
	byName := groupIndex(snap)
	order := []string{main}
	stats := map[string]*routeStat{main: {}}
	for _, c := range conns {
		if c.IsInner() || c.CaptureReturn {
			continue // an INNER or capture-return connection is counted on its outer/client leg
		}
		chains := c.Chains
		if c.CaptureLeg {
			if len(c.CaptureReturnChains) == 0 {
				continue // never expose LANFLOW-MITM-* in the exit map
			}
			chains = c.CaptureReturnChains
		}
		if len(chains) == 0 {
			continue
		}
		g := chains[0]
		if g == "DIRECT" || g == "REJECT" || g == probeGroup {
			continue
		}
		if mode == model.ModeGlobal {
			g = "GLOBAL"
		}
		st, ok := stats[g]
		if !ok {
			st = &routeStat{}
			stats[g] = st
			order = append(order, g)
		}
		st.speed += c.UpSpeed + c.DownSpeed
		st.count++
		if !st.hasNew || c.Start.After(st.newest.Start) {
			st.newest, st.hasNew = c, true
		}
	}
	routes := make([]model.ExitRoute, 0, len(order))
	for _, g := range order {
		st := stats[g]
		node := resolveNodeMap(byName, g)
		newestChains := st.newest.Chains
		if st.newest.CaptureLeg && len(st.newest.CaptureReturnChains) > 0 {
			newestChains = st.newest.CaptureReturnChains
		}
		if st.hasNew && len(newestChains) > 0 {
			// the connection knows the real final node (last chain entry)
			node = newestChains[len(newestChains)-1]
		}
		info, ok := exits[node]
		if !ok {
			info = model.ExitInfo{Node: node, Source: model.LocateUnknown}
		}
		routes = append(routes, model.ExitRoute{Group: g, Node: node, Exit: info, Speed: st.speed, Connections: st.count, Main: g == main})
	}
	return routes
}

// dialerMap is the dialer-proxy settings of the runtime config: by node
// of the configuration's proxies, and by proxy provider (its own
// dialer-proxy or override.dialer-proxy, for all of its nodes).
type dialerMap struct {
	nodes     map[string]string
	providers map[string]string
}

// dialersOf reads the dialer-proxy settings of a runtime config.
func dialersOf(yamlText []byte) dialerMap {
	var doc struct {
		Proxies []struct {
			Name   string `yaml:"name"`
			Dialer string `yaml:"dialer-proxy"`
		} `yaml:"proxies"`
		Providers map[string]struct {
			Dialer   string `yaml:"dialer-proxy"`
			Override struct {
				Dialer string `yaml:"dialer-proxy"`
			} `yaml:"override"`
		} `yaml:"proxy-providers"`
	}
	var out dialerMap
	if err := yaml.Unmarshal(yamlText, &doc); err != nil {
		return out
	}
	for _, p := range doc.Proxies {
		if d := strings.TrimSpace(p.Dialer); d != "" && p.Name != "" {
			if out.nodes == nil {
				out.nodes = map[string]string{}
			}
			out.nodes[p.Name] = d
		}
	}
	for name, pv := range doc.Providers {
		d := strings.TrimSpace(pv.Override.Dialer)
		if d == "" {
			d = strings.TrimSpace(pv.Dialer)
		}
		if d != "" {
			if out.providers == nil {
				out.providers = map[string]string{}
			}
			out.providers[name] = d
		}
	}
	return out
}

// dialerOf is the dialer-proxy node dials through ("" = none).
func (d dialerMap) dialerOf(node string, snap model.ProxySnapshot) string {
	if v := d.nodes[node]; v != "" {
		return v
	}
	if p, ok := snap.Proxies[node]; ok && p.Provider != "" {
		return d.providers[p.Provider]
	}
	return ""
}

// chainHops counts the hops of a connection: the nodes (non-group
// entries) of its chain, plus the hops its final node reaches through
// dialer-proxy, followed in the runtime config (a group resolves to the
// node it selects). The core lists a dialer-proxy hop not in the chain
// but as a separate INNER connection, so the chain alone says 1. This
// covers the chains Lanflow generates (their clones carry dialer-proxy)
// and those a subscription or override writes.
func chainHops(chain []string, snap model.ProxySnapshot, dialers dialerMap) int {
	return chainHopsMap(chain, groupIndex(snap), snap, dialers)
}

func chainHopsMap(chain []string, byName map[string]model.ProxyGroup, snap model.ProxySnapshot, dialers dialerMap) int {
	n := 0
	for _, c := range chain {
		if _, ok := byName[c]; !ok {
			n++
		}
	}
	if len(chain) == 0 {
		return n
	}
	seen := map[string]bool{}
	cur := chain[len(chain)-1]
	for i := 0; i < 16; i++ {
		seen[cur] = true
		d := dialers.dialerOf(cur, snap)
		if d == "" {
			break
		}
		d = resolveNodeMap(byName, d)
		if seen[d] || d == "DIRECT" || d == "REJECT" {
			break
		}
		n++
		cur = d
	}
	return n
}

func placePtrEqual(a, b *model.Place) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func endpointInfoEqual(a, b model.EndpointInfo) bool {
	return a.IP == b.IP &&
		a.ISP == b.ISP &&
		a.ASN == b.ASN &&
		a.BoundIface == b.BoundIface &&
		a.PastVPN == b.PastVPN &&
		placePtrEqual(a.Place, b.Place)
}

func endpointPtrEqual(a, b *model.EndpointInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return endpointInfoEqual(*a, *b)
}

func exitInfoEqual(a, b model.ExitInfo) bool {
	return a.Node == b.Node &&
		a.Source == b.Source &&
		a.Colo == b.Colo &&
		a.Path == b.Path &&
		a.PathNote == b.PathNote &&
		a.ChainHops == b.ChainHops &&
		a.MeasuredAt.Equal(b.MeasuredAt) &&
		placePtrEqual(a.Place, b.Place) &&
		endpointInfoEqual(a.Exit, b.Exit) &&
		endpointPtrEqual(a.Entry, b.Entry)
}

func exitRoutesEqual(a, b []model.ExitRoute) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	for i := range a {
		if a[i].Group != b[i].Group ||
			a[i].Node != b[i].Node ||
			a[i].Speed != b[i].Speed ||
			a[i].Connections != b[i].Connections ||
			a[i].Main != b[i].Main ||
			!exitInfoEqual(a[i].Exit, b[i].Exit) {
			return false
		}
	}
	return true
}

// rebuildRoutes recomputes the exit routes from the current connections and
// proxies, filling in exit info (name guess / cached probe + path analysis)
// for nodes not seen before. Runs off the UI thread. The routes are built
// under the lock (map lookups only, no copies of the exit tables); only
// the guesses and path analyses of new nodes run outside it. TopicExits is
// emitted only when the routes changed.
func (s *Service) rebuildRoutes() {
	s.mu.Lock()
	if s.state.st.Core != model.CoreRunning {
		changed := s.state.routes != nil
		s.state.routes = nil
		s.mu.Unlock()
		if changed {
			s.em.emit(TopicExits)
		}
		return
	}
	conns := s.state.conns
	snap := s.state.proxies
	mode := s.state.st.Mode
	routes := buildRoutes(conns, snap, mode, s.state.exits)
	fills := s.routeFillsLocked(routes, conns, snap)
	if len(fills) == 0 {
		changed := !exitRoutesEqual(routes, s.state.routes)
		s.state.routes = routes
		s.mu.Unlock()
		if changed {
			s.em.emit(TopicExits)
		}
		return
	}
	known := make(map[string]model.ExitInfo, len(fills))
	for _, f := range fills {
		if info, ok := s.state.exits[f.node]; ok {
			known[f.node] = info
		}
	}
	s.mu.Unlock()

	updated := make(map[string]model.ExitInfo, len(fills))
	for _, f := range fills {
		info, ok := known[f.node]
		if !ok || info.Source != model.LocateProbe {
			info = s.d.loc.Guess(f.node)
			info.Node = f.node
		}
		if f.entry != "" {
			s.d.loc.Analyze(&info, f.entry, f.hops)
		}
		updated[f.node] = info
	}
	s.mu.Lock()
	for n, info := range updated {
		if cur, ok := s.state.exits[n]; ok && cur.Source == model.LocateProbe && info.Source != model.LocateProbe {
			continue // a probe finished meanwhile; keep it
		}
		s.state.exits[n] = info
	}
	for _, f := range fills {
		s.state.exitEntry[f.node] = f.entry
	}
	routes = buildRoutes(conns, snap, mode, s.state.exits)
	changed := !exitRoutesEqual(routes, s.state.routes)
	s.state.routes = routes
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicExits)
	}
}

// routeFill is a node whose exit info must be guessed or re-analysed.
type routeFill struct {
	node  string
	entry string // the node's entry address seen in its newest connection
	hops  int
}

// routeFillsLocked lists the route nodes with no exit info yet, or whose
// entry address changed since the last analysis; call with mu held.
func (s *Service) routeFillsLocked(routes []model.ExitRoute, conns []model.Connection, snap model.ProxySnapshot) []routeFill {
	if len(routes) == 0 {
		return nil
	}
	byGroup := map[string]model.Connection{}
	for _, c := range conns {
		if len(c.Chains) == 0 || c.IsInner() {
			continue
		}
		if prev, ok := byGroup[c.Chains[0]]; !ok || c.Start.After(prev.Start) {
			byGroup[c.Chains[0]] = c
		}
	}
	var fills []routeFill
	var byName map[string]model.ProxyGroup
	for _, r := range routes {
		_, known := s.state.exits[r.Node]
		c, hasConn := byGroup[r.Group]
		entry := ""
		if hasConn {
			entry = c.RemoteDestination
		}
		if !known || (entry != "" && s.state.exitEntry[r.Node] != entry) {
			hops := 1
			if hasConn {
				if byName == nil {
					byName = groupIndex(snap)
				}
				hops = chainHopsMap(c.Chains, byName, snap, s.state.dialers)
			}
			fills = append(fills, routeFill{r.Node, entry, hops})
		}
	}
	return fills
}

// pruneExits drops the exit info of nodes the running config no longer
// has (after a reload), so the tables do not grow with every
// subscription ever used.
func (s *Service) pruneExits() {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, complete := s.probeNodesLocked()
	nodes := snap.Proxies
	if len(s.state.proxies.Proxies) == 0 || !complete {
		return // no snapshot (the refresh failed): keep everything
	}
	for n := range s.state.exits {
		if _, ok := nodes[n]; !ok {
			delete(s.state.exits, n)
		}
	}
	for n := range s.state.exitEntry {
		if _, ok := nodes[n]; !ok {
			delete(s.state.exitEntry, n)
		}
	}
	// The 检测 page's reports of nodes that are gone (probe.go).
	// The direct connection is no node, and a report still
	// being written belongs to its probe.
	pr := &s.state.probe
	for n, rep := range pr.ip {
		if _, ok := nodes[n]; !ok && n != model.ProbeDirect && !rep.Running {
			delete(pr.ip, n)
		}
	}
	for n := range pr.addrs {
		if _, ok := nodes[n]; !ok && n != model.ProbeDirect && !pr.ip[n].Running {
			delete(pr.addrs, n)
		}
	}
	for _, services := range []map[string]model.UnlockReport{pr.unlock, pr.reach} {
		for n, rep := range services {
			if _, ok := nodes[n]; !ok && n != model.ProbeDirect && !rep.Running {
				delete(services, n)
			}
		}
	}
	for n, rep := range pr.stable {
		if _, ok := nodes[n]; !ok && n != model.ProbeDirect && !rep.Running {
			delete(pr.stable, n)
		}
	}
}

// storeExit records a probe result and refreshes the routes.
func (s *Service) storeExit(info model.ExitInfo) {
	s.mu.Lock()
	moved := s.setExitLocked(info)
	s.mu.Unlock()
	if moved {
		s.em.emit(TopicProxies)
	}
	s.rebuildRoutes()
}

// setExitLocked records where a node exits and reports whether that is another
// country than Proxies() told. Call with mu held.
func (s *Service) setExitLocked(info model.ExitInfo) (moved bool) {
	moved = measuredCountry(info) != measuredCountry(s.state.exits[info.Node])
	s.state.exits[info.Node] = info
	return moved
}

// measuredCountry is the ISO code of the country info was measured in, ""
// when it only says what the node's name does.
func measuredCountry(info model.ExitInfo) string {
	if info.Source != model.LocateProbe || info.Place == nil {
		return ""
	}
	return info.Place.Country
}

// errProbeGroupBusy is returned when the probe group stays in use by
// another probe (检测 page) for as long as the caller may wait.
var errProbeGroupBusy = i18n.Error("其他检测正在使用探测通道，请稍后再试。")

// probeNode measures one node through the probe listener and analyses its
// path. Like every probe that selects in the probe group it holds
// probeExitMu (probe.go); it waits for it as long as ctx allows.
func (s *Service) probeNode(ctx context.Context, node string) error {
	if !s.lockProbeExit(ctx) {
		return errProbeGroupBusy
	}
	defer s.probeExitMu.Unlock()
	return s.probeNodeLocked(ctx, node)
}

// lockProbeExit takes probeExitMu, giving up when ctx ends first; it
// reports whether the caller now holds it.
func (s *Service) lockProbeExit(ctx context.Context) bool {
	return s.probeExitMu.LockContext(ctx)
}

// probeNodeLocked is probeNode for a caller that holds probeExitMu.
func (s *Service) probeNodeLocked(ctx context.Context, node string) error {
	s.mu.Lock()
	port := s.state.probePort
	running := s.state.st.Core == model.CoreRunning
	var entry string
	var hops int
	for _, c := range s.state.conns {
		if len(c.Chains) > 0 && c.Chains[len(c.Chains)-1] == node && c.RemoteDestination != "" && !c.IsInner() {
			entry, hops = c.RemoteDestination, chainHops(c.Chains, s.state.proxies, s.state.dialers)
		}
	}
	s.mu.Unlock()
	if !running {
		return errCoreNotRunning
	}
	if port == 0 {
		return errors.New(i18n.T("探测端口不可用"))
	}
	sel := func(ctx context.Context, n string) error {
		return s.d.ctrl.SelectProxy(ctx, probeGroup, s.probeMember(n))
	}
	info, err := s.d.loc.Probe(ctx, sel, port, node)
	if err != nil {
		return err
	}
	info.Node = node
	if entry != "" {
		s.d.loc.Analyze(&info, entry, hops)
	}
	s.mu.Lock()
	s.state.exitEntry[node] = entry
	s.mu.Unlock()
	s.storeExit(info)
	return nil
}

// probeMember is what the probe group selects to go out through node: the
// node itself, or for a chain's last clone (not a member: the clones are
// kept out of the probe group, profile/chains.go) the chain's group.
func (s *Service) probeMember(node string) string {
	if !profile.IsChainClone(node) {
		return node
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.state.proxies.Groups {
		if len(g.All) == 1 && g.All[0] == node {
			return g.Name
		}
	}
	return node
}

// ProbeExits measures every current route's exit via Cloudflare trace.
func (s *Service) ProbeExits() error {
	s.mu.Lock()
	allowed := s.state.settings.ProbeExits
	running := s.state.st.Core == model.CoreRunning
	mode := s.state.st.Mode
	routes := append([]model.ExitRoute(nil), s.state.routes...)
	s.mu.Unlock()
	if !running {
		return errCoreNotRunning
	}
	if !allowed {
		return errors.New(i18n.T("「实测节点出口位置」已在设置中关闭。打开后才能实测。"))
	}
	if mode == model.ModeDirect {
		return errors.New(i18n.T("直连模式下流量不经过节点，没有出口可以实测。"))
	}
	seen := map[string]bool{}
	var firstErr error
	for _, r := range routes {
		if r.Node == "" || r.Node == "DIRECT" || r.Node == "REJECT" || seen[r.Node] {
			continue
		}
		seen[r.Node] = true
		ctx, cancel := s.svcCtx(probeTimeout)
		err := s.probeNode(ctx, r.Node)
		cancel()
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf(i18n.T("实测「%s」失败：%v"), r.Node, err)
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return nil
}

// scheduleMainProbe probes the main group's exit 3 s after the last call
// (debounced), when probes are allowed.
func (s *Service) scheduleMainProbe() {
	s.mu.Lock()
	allowed := s.state.settings.ProbeExits
	s.mu.Unlock()
	if !allowed || s.rootCtx.Err() != nil {
		return
	}
	s.probeMu.Lock()
	defer s.probeMu.Unlock()
	if s.probeTimer != nil {
		s.probeTimer.Stop()
	}
	s.probeTimer = s.afterFunc(probeDebounce, s.runMainProbe)
}

// runMainProbe is the automatic probe of the main group's exit. While
// another probe uses the probe group (an unlock check, a region scan: up
// to minutes) it does not wait and does not switch the group under it; it
// is put off by another debounce instead.
func (s *Service) runMainProbe() {
	s.mu.Lock()
	snap := s.state.proxies
	mode := s.state.st.Mode
	running := s.state.st.Core == model.CoreRunning
	s.mu.Unlock()
	if !running || mode == model.ModeDirect {
		return
	}
	main := snap.MainGroup
	if mode == model.ModeGlobal {
		main = "GLOBAL"
	}
	node := resolveNode(snap, main)
	if node == "" || node == "DIRECT" || node == "REJECT" || node == main {
		return
	}
	if !s.probeExitMu.TryLock() {
		s.scheduleMainProbe()
		return
	}
	defer s.probeExitMu.Unlock()
	ctx, cancel := s.svcCtx(probeTimeout)
	defer cancel()
	_ = s.probeNodeLocked(ctx, node)
}

// youBackoff spaces the retries of the direct public endpoint lookup
// (Cloudflare trace through DIRECT); the last value repeats. Tests shorten it.
var youBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 2 * time.Minute, 5 * time.Minute}

// fetchYou looks up the user's direct public endpoint once per core start,
// retrying with backoff while the network is not there yet.
func (s *Service) fetchYou() {
	s.mu.Lock()
	done := s.state.youDone
	s.state.youDone = true
	s.mu.Unlock()
	if done {
		return
	}
	s.fetchYouLoop()
}

// refreshYou looks the direct public endpoint up again now (network change,
// wake, 「重新测试」), superseding a lookup still retrying.
func (s *Service) refreshYou() {
	s.mu.Lock()
	s.state.youDone = true
	s.mu.Unlock()
	s.goBackground(s.fetchYouLoop)
}

// youWithoutVPN looks the direct public endpoint up that a phone's VPN was in
// the way of, as that has stopped or may have: the retries come too far apart.
func (s *Service) youWithoutVPN() {
	s.mu.Lock()
	missed := s.state.net.PublicIPStatus == model.PublicIPUnderVPN
	s.mu.Unlock()
	if missed {
		s.refreshYou()
	}
}

// forgetYou drops the direct public endpoint: it was another network's. A
// lookup still going must not write it again. Call it when the network
// changes, before refreshYou looks the new one up.
func (s *Service) forgetYou() {
	s.mu.Lock()
	s.state.youGen++
	s.state.youBusy = false
	known := s.state.you != nil
	s.state.you = nil
	s.mu.Unlock()
	if known {
		s.em.emit(TopicExits)
	}
}

// fetchYouLoop tries the lookup until it succeeds, the service shuts down
// or a newer loop supersedes it. NetInfo().PublicIPStatus follows along so
// the 网络 page can say why there is none instead of waiting forever.
func (s *Service) fetchYouLoop() {
	if s.rootCtx.Err() != nil {
		return
	}
	s.mu.Lock()
	s.state.youGen++
	gen := s.state.youGen
	s.state.youBusy = true
	s.state.net.PublicIPStatus = "fetching"
	s.mu.Unlock()
	s.em.emit(TopicNet)
	for attempt := 0; s.rootCtx.Err() == nil; attempt++ {
		ctx, cancel := s.svcCtx(probeTimeout)
		info, err := s.d.loc.Direct(ctx)
		cancel()
		s.mu.Lock()
		if gen != s.state.youGen {
			s.mu.Unlock()
			return // a newer lookup took over
		}
		if err == nil {
			s.state.you = &info
			s.state.youBusy = false
			s.state.net.PublicIPStatus, s.state.net.PublicIPError = "ok", ""
			s.mu.Unlock()
			s.em.emit(TopicExits, TopicNet)
			return
		}
		s.state.net.PublicIPStatus, s.state.net.PublicIPError = "failed", err.Error()
		if errors.Is(err, errTunnelDirect) {
			s.state.net.PublicIPStatus, s.state.net.PublicIPError = model.PublicIPUnderVPN, ""
		}
		if onAndroid() && s.background.Load() {
			s.state.youBusy = false
			s.state.youDone = false
			s.mu.Unlock()
			s.em.emit(TopicNet)
			return
		}
		s.mu.Unlock()
		s.em.emit(TopicNet)
		wait := youBackoff[min(attempt, len(youBackoff)-1)]
		select {
		case <-s.rootCtx.Done():
			return
		case <-time.After(wait):
		}
	}
}
