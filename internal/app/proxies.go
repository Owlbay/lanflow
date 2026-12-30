package app

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

func proxySnapshotEqual(a, b model.ProxySnapshot) bool {
	if a.MainGroup != b.MainGroup || len(a.Groups) != len(b.Groups) || len(a.Proxies) != len(b.Proxies) {
		return false
	}
	for i := range a.Groups {
		ag, bg := &a.Groups[i], &b.Groups[i]
		if ag.Name != bg.Name || ag.Type != bg.Type || ag.Now != bg.Now || ag.Fixed != bg.Fixed || ag.Hidden != bg.Hidden || ag.Icon != bg.Icon || !slices.Equal(ag.All, bg.All) {
			return false
		}
	}
	for k, av := range a.Proxies {
		bv, ok := b.Proxies[k]
		if !ok ||
			av.Name != bv.Name ||
			av.Type != bv.Type ||
			av.UDP != bv.UDP ||
			av.Delay != bv.Delay ||
			av.Testing != bv.Testing ||
			av.Provider != bv.Provider ||
			av.ExitCountry != bv.ExitCountry ||
			!slices.Equal(av.DelayHistory, bv.DelayHistory) {
			return false
		}
	}
	return true
}

func proxyProvidersEqual(a, b []model.ProxyProvider) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	for i := range a {
		ap, bp := &a[i], &b[i]
		if ap.Name != bp.Name ||
			ap.VehicleType != bp.VehicleType ||
			ap.TestURL != bp.TestURL ||
			!ap.UpdatedAt.Equal(bp.UpdatedAt) ||
			ap.Upload != bp.Upload ||
			ap.Download != bp.Download ||
			ap.Total != bp.Total ||
			!ap.Expire.Equal(bp.Expire) ||
			ap.Updating != bp.Updating ||
			ap.Checking != bp.Checking ||
			!slices.Equal(ap.Proxies, bp.Proxies) {
			return false
		}
	}
	return true
}

const (
	probeGroup          = "LANFLOW-PROBE"
	defaultDelayURL     = "https://www.gstatic.com/generate_204"
	defaultDelayTimeout = 5 * time.Second
	minDelayTimeout     = 1000  // ms
	maxDelayTimeout     = 20000 // ms
)

// validDelayURL reports whether u is an http(s) URL a delay test can use.
func validDelayURL(u string) bool {
	u = strings.TrimSpace(u)
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != ""
}

// validDelayTimeout reports whether ms is within 1000–20000.
func validDelayTimeout(ms int) bool { return ms >= minDelayTimeout && ms <= maxDelayTimeout }

// delayParams returns the URL and timeout every delay test uses
// (Settings.DelayURL / DelayTimeoutMs, docs/design.md §5.8).
func (s *Service) delayParams() (string, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ms := s.state.settings.DelayURL, s.state.settings.DelayTimeoutMs
	if !validDelayURL(u) {
		u = defaultDelayURL
	}
	if !validDelayTimeout(ms) {
		return u, defaultDelayTimeout
	}
	return u, time.Duration(ms) * time.Millisecond
}

var errCoreNotRunning = i18n.Error("内核未启动。请先启动内核。")

// groupTypes maps Mihomo's adapter type names to the normalized group kinds.
var groupTypes = map[string]model.GroupType{
	"Selector":    model.GroupSelect,
	"URLTest":     model.GroupURLTest,
	"Fallback":    model.GroupFallback,
	"LoadBalance": model.GroupLoadBalance,
	"Relay":       model.GroupRelay,
}

// buildSnapshot turns GET /proxies into the UI view: groups in config order
// (GLOBAL's member list lists the groups in config order; GLOBAL itself goes
// last), normalized types, the probe group hidden, delays from the last
// history entry, and the main group.
func buildSnapshot(raw map[string]controller.Proxy, testing map[string]bool, mainPref string) model.ProxySnapshot {
	snap := model.ProxySnapshot{Proxies: make(map[string]model.Proxy, len(raw))}
	for name, p := range raw {
		if name == probeGroup {
			continue
		}
		mp := model.Proxy{Name: name, Type: p.Type, UDP: p.UDP, Provider: p.Provider, Testing: testing[name]}
		if n := len(p.History); n > 0 {
			mp.Delay = p.History[n-1].Delay
			if mp.Delay <= 0 {
				mp.Delay = -1
			}
			const maxHistory = 8
			start := max(0, n-maxHistory)
			hist := make([]int, 0, n-start)
			for _, h := range p.History[start:] {
				d := h.Delay
				if d <= 0 {
					d = -1
				}
				hist = append(hist, d)
			}
			mp.DelayHistory = hist
		}
		snap.Proxies[name] = mp
	}
	// order: GLOBAL.all lists DIRECT, REJECT, nodes, then groups in config order.
	var order []string
	seen := map[string]bool{}
	add := func(name string) {
		if seen[name] || name == probeGroup || name == "GLOBAL" {
			return
		}
		p, ok := raw[name]
		if !ok {
			return
		}
		if _, isGroup := groupTypes[p.Type]; !isGroup {
			return
		}
		seen[name] = true
		order = append(order, name)
	}
	if g, ok := raw["GLOBAL"]; ok {
		for _, n := range g.All {
			add(n)
		}
	}
	// groups not reachable from GLOBAL (should not happen): append sorted for stability.
	var rest []string
	for name, p := range raw {
		if _, isGroup := groupTypes[p.Type]; isGroup && !seen[name] && name != "GLOBAL" && name != probeGroup {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	order = append(order, rest...)
	if _, ok := raw["GLOBAL"]; ok {
		order = append(order, "GLOBAL")
	}
	for _, name := range order {
		p := raw[name]
		g := model.ProxyGroup{Name: name, Type: groupTypes[p.Type], Now: p.Now, Fixed: p.Fixed, Hidden: p.Hidden}
		if g.Type == "" {
			g.Type = model.GroupSelect
		}
		for _, m := range p.All {
			if m != probeGroup {
				g.All = append(g.All, m)
			}
		}
		if g.Type == model.GroupLoadBalance {
			g.Now = ""
			g.Fixed = ""
		}
		// cache.db 按组名记住固定节点；订阅更新删掉该节点后内核仍报告 fixed，
		// 但实际已回到自动选择，这里不再显示为已固定。
		if g.Fixed != "" && !slices.Contains(g.All, g.Fixed) {
			g.Fixed = ""
		}
		snap.Groups = append(snap.Groups, g)
	}
	snap.MainGroup = pickMainGroup(snap.Groups, mainPref)
	snap.ApplyGroupDelays()
	return snap
}

// pickMainGroup returns pref when it is a group, else the first visible
// select group, else the first group.
func pickMainGroup(groups []model.ProxyGroup, pref string) string {
	if pref != "" {
		for _, g := range groups {
			if g.Name == pref {
				return pref
			}
		}
	}
	for _, g := range groups {
		if g.Type == model.GroupSelect && !g.Hidden && g.Name != "GLOBAL" {
			return g.Name
		}
	}
	for _, g := range groups {
		if g.Name != "GLOBAL" {
			return g.Name
		}
	}
	if len(groups) > 0 {
		return groups[0].Name
	}
	return ""
}

// groupIndex builds a name→group lookup table once for repeated resolution.
func groupIndex(snap model.ProxySnapshot) map[string]model.ProxyGroup {
	byName := make(map[string]model.ProxyGroup, len(snap.Groups))
	for _, g := range snap.Groups {
		byName[g.Name] = g
	}
	return byName
}

// resolveNodeMap follows group selections down to a node name using a prebuilt map.
func resolveNodeMap(byName map[string]model.ProxyGroup, name string) string {
	for i := 0; i < 16; i++ {
		g, ok := byName[name]
		if !ok || g.Now == "" {
			return name
		}
		name = g.Now
	}
	return name
}

// resolveNode follows group selections down to a node name.
func resolveNode(snap model.ProxySnapshot, name string) string {
	return resolveNodeMap(groupIndex(snap), name)
}

// refreshProxies reloads GET /proxies (and the proxy-providers) into the
// snapshot.
func (s *Service) refreshProxies() {
	if !s.running() {
		return
	}
	var parent context.Context // none: rootCtx
	s.refreshProxiesCtx(parent)
}

// refreshProxiesCtx is refreshProxies bounded by parent (nil = rootCtx).
// TopicProxies and the routes are only redone when the snapshot changed.
func (s *Service) refreshProxiesCtx(parent context.Context) {
	if !s.running() {
		return
	}
	ctx, cancel := s.ctrlCtx(parent, ctrlTimeout)
	raw, err := s.d.ctrl.Proxies(ctx)
	cancel()
	if err != nil {
		return
	}
	s.mu.Lock()
	s.dropCancelledDelaysLocked(raw)
	s.state.rawProxy = raw
	snap := buildSnapshot(raw, s.state.testing, s.state.settings.MainGroup)
	changed := !proxySnapshotEqual(snap, s.state.proxies)
	countChanged := visibleGroupCount(snap.Groups) != visibleGroupCount(s.state.proxies.Groups)
	s.state.proxies = snap
	s.state.snapPending = false
	s.mu.Unlock()
	if changed {
		if countChanged {
			s.em.emit(TopicProxies, TopicStatus)
		} else {
			s.em.emit(TopicProxies)
		}
	}
	// 先刷新权威代理集合成员清单，再判断节点是暂时缺失还是已从订阅中消失。
	providersReady := s.refreshProxyProvidersCtx(parent)
	s.endLostProbeRuns() // an updated proxy provider may have dropped a node
	s.mu.Lock()
	fallbackNotices := s.collectFixedFallbackNoticesLocked(s.state.proxies, s.state.rawProxy, providersReady)
	s.mu.Unlock()
	for _, n := range fallbackNotices {
		s.Raise(n)
	}
	if changed {
		s.rebuildRoutes()
	}
}

// hasLoadedMembers 判断代理组是否已加载出除占位兜底（COMPATIBLE）之外的实际成员，
// 用于在 proxy-provider 尚未拉取完成时跳过回退提醒，避免把未就绪占位态误判为不可用回退。
func hasLoadedMembers(all []string) bool {
	for _, m := range all {
		if m != "" && m != "COMPATIBLE" && m != probeGroup {
			return true
		}
	}
	return false
}

// collectFixedFallbackNoticesLocked 检测自动选择分组的固定节点是否因不可用而回退到其他节点，
// 仅在状态首次进入回退（或固定目标变化）时生成应用内 Toast 提醒，避免轮询重复刷屏。
// 去重表 fixedFallbackNotified 故意跨内核启停生命周期保留（不随 StopCore/StartCore 清空），
// 仅在有效快照确认恢复、原始内核取消固定、更换固定目标或分组消失时释放；
// 若原始内核仍保留 Fixed，仅因当前部分成员快照暂缺该节点而被 buildSnapshot 过滤隐藏，则保留去重不误释放。
// 恢复后同一固定节点再次回退时，fixedFallbackCooldown 内不重复提醒；更换固定目标或取消固定不受冷却限制。
func (s *Service) collectFixedFallbackNoticesLocked(snap model.ProxySnapshot, raw map[string]controller.Proxy, providersReady bool) []Notice {
	var notices []Notice
	seen := make(map[string]bool, len(snap.Groups))
	for _, g := range snap.Groups {
		if !g.CanFix() || g.Hidden {
			continue
		}
		seen[g.Name] = true
		// 内核仍处于未选出/COMPATIBLE 占位态或成员尚未加载完成时，跳过回退提醒且不改动去重表。
		if g.Now == "" || g.Now == "COMPATIBLE" || !hasLoadedMembers(g.All) {
			continue
		}

		fixed := g.Fixed
		missingFromGroup := fixed == ""
		if missingFromGroup {
			fixed = raw[g.Name].Fixed
		}
		if fixed == "" || fixed == g.Now {
			delete(s.state.fixedFallbackNotified, g.Name)
			if fixed == "" {
				// 取消固定后重新固定是用户的新操作，不沿用上一次的提醒冷却。
				delete(s.state.fixedFallbackLast, g.Name)
			}
			continue
		}
		if missingFromGroup {
			// provider 清单未成功刷新、正在更新，或仍包含固定节点时，先按部分快照处理并保留去重状态。
			if !providersReady {
				continue
			}
			updating := false
			for _, action := range s.state.pprovBusy {
				if action == "update" {
					updating = true
					break
				}
			}
			if updating {
				continue
			}
			stillInProvider := false
			for _, provider := range s.state.pprovs {
				if slices.Contains(provider.Proxies, fixed) {
					stillInProvider = true
					break
				}
			}
			if stillInProvider {
				continue
			}
		}

		if s.state.fixedFallbackNotified == nil {
			s.state.fixedFallbackNotified = map[string]string{}
		}
		if s.state.fixedFallbackNotified[g.Name] != fixed {
			s.state.fixedFallbackNotified[g.Name] = fixed
			// 同一固定节点反复上线下线时，冷却期内只记录进入回退，不重复弹出提醒。
			now := s.d.now()
			if last, ok := s.state.fixedFallbackLast[g.Name]; ok && last.fixed == fixed && now.Sub(last.at) < fixedFallbackCooldown {
				continue
			}
			if s.state.fixedFallbackLast == nil {
				s.state.fixedFallbackLast = map[string]fixedFallbackStamp{}
			}
			s.state.fixedFallbackLast[g.Name] = fixedFallbackStamp{fixed: fixed, at: now}
			notices = append(notices, NewNotice(EvFixedSwitched,
				i18n.Tf("「%s」已改用 %s", g.Name, g.Now), i18n.Tf("固定的 %s 不可用。", fixed)).About(g.Name))
		}
	}
	for name := range s.state.fixedFallbackNotified {
		if !seen[name] {
			delete(s.state.fixedFallbackNotified, name)
		}
	}
	for name := range s.state.fixedFallbackLast {
		if !seen[name] {
			delete(s.state.fixedFallbackLast, name)
		}
	}
	return notices
}

// fixedFallbackCooldown 是同一组同一固定节点两次回退提醒之间的最短间隔。
const fixedFallbackCooldown = 30 * time.Minute

// fixedFallbackStamp 记录某组最近一次弹出回退提醒时的固定节点与时间。
type fixedFallbackStamp struct {
	fixed string
	at    time.Time
}

// setTesting marks names as being tested (or not) and emits.
func (s *Service) setTesting(names []string, on bool) {
	s.mu.Lock()
	for _, n := range names {
		if on {
			s.state.testing[n] = true
		} else {
			delete(s.state.testing, n)
		}
	}
	s.state.proxies = buildSnapshot(s.state.rawProxy, s.state.testing, s.state.settings.MainGroup)
	s.mu.Unlock()
	s.em.emit(TopicProxies)
}

// delayConcurrency bounds how many nodes are tested at once by testNodes.
const delayConcurrency = 8

// testNodes tests names one by one (delayConcurrency at a time) with the
// usual URL and timeout, recording each result the moment it arrives so
// Proxies() fills in progressively (docs/design.md §5.2 组内测速: 结果逐个出现).
// Emissions are coalesced by the emitter, so a burst of results costs the UI
// at most one redraw per coalesceWindow. It returns when every node is done,
// or CancelDelayTests (or Shutdown) ended the test: complete is false when
// that left a node without a result.
func (s *Service) testNodes(names []string) (complete bool) {
	return s.testNodesWithHead(names, 0)
}

// testNodesWithHead is testNodes, waiting for the first head nodes to finish
// before launching the rest when 0 < head < len(names) so the user's last-used
// node completes without competing for sockets or bandwidth with every other
// node.
func (s *Service) testNodesWithHead(names []string, head int) (complete bool) {
	if len(names) == 0 {
		return true
	}
	t := s.beginDelayTest(names)
	s.em.emit(TopicProxies)
	delayURL, delayTimeout := s.delayParams()
	sem := make(chan struct{}, delayConcurrency)
	var wg sync.WaitGroup
	var results atomic.Int64
	launch := func(n string) bool {
		select {
		case sem <- struct{}{}:
		case <-t.ctx.Done():
		}
		if !s.delayTestStarts(t, n, delayTimeout) {
			return false
		}
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := s.ctrlCtx(t.ctx, delayTimeout+5*time.Second)
			d, err := s.d.ctrl.ProxyDelay(ctx, n, delayURL, delayTimeout)
			cancel()
			if err != nil || d <= 0 {
				d = 0 // Mihomo records a failed test as delay 0; buildSnapshot shows it as 超时
			}
			if s.delayTestDone(t, n, d) {
				results.Add(1)
				s.finishDelay(n, d)
			}
		}(n)
		return true
	}
	if head > 0 && head < len(names) {
		for _, n := range names[:head] {
			if !launch(n) {
				break
			}
		}
		wg.Wait()
		if t.ctx.Err() == nil {
			for _, n := range names[head:] {
				if !launch(n) {
					break
				}
			}
		}
	} else {
		for _, n := range names {
			if !launch(n) {
				break
			}
		}
	}
	wg.Wait()
	s.endDelayTest(t)
	s.flushSnapshot() // the last results, before the refresh below confirms them
	s.refreshProxies()
	return results.Load() == int64(len(names))
}

// delayTests is the delay tests that overlap in time: they share one
// progress (ProxySnapshot.TestDone / TestTotal) and one cancel. Its fields
// but ctx and cancel are guarded by Service.mu.
type delayTests struct {
	ctx         context.Context // ends with CancelDelayTests and Shutdown
	cancel      context.CancelFunc
	runs        int // testNodes calls that have not returned
	done, total int
	left        map[string]int      // nodes without a result → how many tests wait for it
	asked       map[string]delayAsk // nodes the core is testing now
}

// delayAsk is what the core is asked for one node.
type delayAsk struct {
	from, to time.Time // when it may record a result nobody has got yet
	pending  int       // requests without an answer (overlapping tests)
}

// cancelledDelay is a node's test cancelled under way: whatever the core
// records for the node in (from, to] is left out, until a later test asks
// for it again. From then on that test's results count, and only a timeout
// it did not report itself is taken for the cancelled one's.
type cancelledDelay struct {
	from, to time.Time
	retested time.Time // zero: not asked again
	failed   bool      // the last answer since was a timeout
}

// covers reports whether h is left out.
func (c cancelledDelay) covers(h controller.DelayHistory) bool {
	if !h.Time.After(c.from) || h.Time.After(c.to) {
		return false
	}
	if c.retested.IsZero() || h.Time.Before(c.retested) {
		return true
	}
	return h.Delay <= 0 && !c.failed
}

// delayRecordSlack is how long after its timeout a test may still be
// recorded by the core.
const delayRecordSlack = 2 * time.Second

// beginDelayTest counts a test of names in and marks them as being tested,
// under one lock: a CancelDelayTests in between would clear marks that are
// not set yet, and nothing would clear them later. The caller emits.
func (s *Service) beginDelayTest(names []string) *delayTests {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.state.delayTests
	if t == nil {
		t = &delayTests{left: map[string]int{}, asked: map[string]delayAsk{}}
		t.ctx, t.cancel = context.WithCancel(s.rootCtx)
		s.state.delayTests = t
	}
	t.runs++
	t.total += len(names)
	for _, n := range names {
		t.left[n]++
		s.state.testing[n] = true
	}
	s.state.proxies = buildSnapshot(s.state.rawProxy, s.state.testing, s.state.settings.MainGroup)
	return t
}

// delayTestStarts notes that the core is asked to test name now; false when
// the test is over.
func (s *Service) delayTestStarts(t *delayTests, name string, timeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ctx.Err() != nil {
		return false
	}
	now := s.d.now()
	a := t.asked[name]
	if a.pending == 0 {
		a.from = now
	}
	a.to = now.Add(timeout + delayRecordSlack)
	a.pending++
	t.asked[name] = a
	for i := range s.state.cancelledDelays[name] {
		if c := &s.state.cancelledDelays[name][i]; c.retested.IsZero() {
			c.retested = now
		}
	}
	return true
}

// delayTestDone counts the answer for name (0 = a timeout); false when it
// came after the test was cancelled.
func (s *Service) delayTestDone(t *delayTests, name string, delay int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ctx.Err() != nil {
		return false
	}
	t.done++
	if a := t.asked[name]; a.pending > 1 {
		a.pending--
		a.from = s.d.now() // what the core recorded so far counts
		t.asked[name] = a
	} else {
		delete(t.asked, name)
	}
	for i := range s.state.cancelledDelays[name] {
		s.state.cancelledDelays[name][i].failed = delay <= 0
	}
	if t.left[name]--; t.left[name] <= 0 {
		delete(t.left, name)
	}
	return true
}

// endDelayTest counts a test out; the progress is gone with the last one.
func (s *Service) endDelayTest(t *delayTests) {
	s.mu.Lock()
	if t.runs--; t.runs == 0 {
		t.cancel()
		if s.state.delayTests == t {
			s.state.delayTests = nil
		}
	}
	s.mu.Unlock()
	s.em.emit(TopicProxies)
}

// CancelDelayTests ends every delay test in progress. The core cannot be
// told to stop: it finishes the nodes it is testing and records them, which
// dropCancelledDelaysLocked leaves out.
func (s *Service) CancelDelayTests() error {
	s.cancelAutoDelayRetry()
	s.mu.Lock()
	t := s.state.delayTests
	if t == nil {
		s.mu.Unlock()
		return nil
	}
	s.state.delayTests = nil
	t.cancel()
	for n := range t.left {
		delete(s.state.testing, n)
	}
	if s.state.cancelledDelays == nil {
		s.state.cancelledDelays = map[string][]cancelledDelay{}
	}
	for n, a := range t.asked {
		s.state.cancelledDelays[n] = append(s.state.cancelledDelays[n], cancelledDelay{from: a.from, to: a.to})
	}
	s.state.proxies = buildSnapshot(s.state.rawProxy, s.state.testing, s.state.settings.MainGroup)
	s.mu.Unlock()
	s.em.emit(TopicProxies)
	return nil
}

// dropCancelledDelaysLocked takes out of raw, a fresh GET /proxies, what the
// core recorded for tests cancelled under way, so that their nodes keep the
// delay from before instead of turning into 超时 seconds later. mu must be
// held.
func (s *Service) dropCancelledDelaysLocked(raw map[string]controller.Proxy) {
	now := s.d.now()
	for name, cancelled := range s.state.cancelledDelays {
		p := raw[name]
		kept := make([]controller.DelayHistory, 0, len(p.History))
		used := make([]bool, len(cancelled))
		for _, h := range p.History {
			drop := false
			for i, c := range cancelled {
				if c.covers(h) {
					used[i], drop = true, true
				}
			}
			if !drop {
				kept = append(kept, h)
			}
		}
		if len(kept) < len(p.History) {
			p.History = kept
			raw[name] = p
		}
		var open []cancelledDelay
		for i, c := range cancelled {
			// Over when it recorded nothing, or long out of the core's history.
			if used[i] || !now.After(c.to) {
				open = append(open, c)
			}
		}
		if len(open) == 0 {
			delete(s.state.cancelledDelays, name)
		} else {
			s.state.cancelledDelays[name] = open
		}
	}
}

// finishDelay records one node's result: appends it to the cached history
// (so the snapshot shows it before the next GET /proxies) and clears the
// node's testing flag. The snapshot is rebuilt once per coalesceWindow for
// however many results arrived (rebuilding per result made a group test
// O(N²)); the emitter coalesces the redraws the same way.
func (s *Service) finishDelay(name string, delay int) {
	s.mu.Lock()
	if p, ok := s.state.rawProxy[name]; ok {
		const maxHistory = 8
		p.History = append(p.History, controller.DelayHistory{Time: s.d.now(), Delay: delay})
		if len(p.History) > maxHistory {
			p.History = append([]controller.DelayHistory(nil), p.History[len(p.History)-maxHistory:]...)
		}
		s.state.rawProxy[name] = p
	}
	delete(s.state.testing, name)
	pending := s.state.snapPending
	s.state.snapPending = true
	s.mu.Unlock()
	if !pending {
		s.afterFunc(coalesceWindow, s.flushSnapshot)
	}
}

// flushSnapshot rebuilds the proxies snapshot after delay results and
// emits; nothing happens when a full refresh rebuilt it meanwhile.
func (s *Service) flushSnapshot() {
	s.mu.Lock()
	if !s.state.snapPending {
		s.mu.Unlock()
		return
	}
	s.state.snapPending = false
	s.state.proxies = buildSnapshot(s.state.rawProxy, s.state.testing, s.state.settings.MainGroup)
	s.mu.Unlock()
	s.em.emit(TopicProxies)
}

// isSelectGroup reports whether group is a manual selector group (or GLOBAL)
// whose choice Lanflow persists in selections.json.
func (s *Service) isSelectGroup(group string) bool {
	if group == "GLOBAL" {
		return true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, g := range s.state.proxies.Groups {
		if g.Name == group {
			return g.Type == model.GroupSelect
		}
	}
	return true
}

// SelectProxy selects name in group (for selector groups) or fixes name in
// url-test / fallback groups.
func (s *Service) SelectProxy(group, name string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	err := s.d.ctrl.SelectProxy(ctx, group, name)
	cancel()
	if err != nil {
		return fmt.Errorf(i18n.T("切换「%s」到「%s」失败：%v"), group, name, err)
	}
	// 非 selector 分组（如 url-test/fallback）的固定状态仅依赖内核运行时与 cache.db，
	// 不写入应用层 selections.json。
	if s.isSelectGroup(group) {
		s.rememberSelection(group, name)
	}
	s.refreshProxies()
	s.scheduleMainProbe()
	s.disconnectGroup(group)
	s.pushAndroidNotification(true)
	s.pushAndroidExternalState()
	return nil
}

// UnfixProxy 取消非 selector 分组（如 url-test、fallback）的手动固定节点，恢复自动选择。
func (s *Service) UnfixProxy(group string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	err := s.d.ctrl.UnfixProxy(ctx, group)
	cancel()
	if err != nil {
		return fmt.Errorf(i18n.T("取消「%s」固定节点失败：%v"), group, err)
	}
	s.refreshProxies()
	s.scheduleMainProbe()
	s.disconnectGroup(group)
	s.pushAndroidNotification(true)
	s.pushAndroidExternalState()
	return nil
}

// ShouldCloseOnSwitch reports whether an active connection should be closed
// when its proxy group switches nodes. When keepLong is true, interactive
// remote-control ports (SSH/RDP/VNC) and active high-throughput non-web flows
// are preserved so long-lived sessions are not disrupted.
func ShouldCloseOnSwitch(c model.Connection, keepLong bool) bool {
	if !keepLong {
		return true
	}
	_, port, err := net.SplitHostPort(c.Host)
	if err != nil {
		port = ""
	}
	switch port {
	case "22", "2222", "3389", "5900":
		return false
	case "80", "443", "8080", "8443":
		return true
	}
	return c.UpSpeed+c.DownSpeed < 64<<10
}

// disconnectGroup closes the active connections going through group when
// Settings.DisconnectOnSwitch asks for it (切换节点时断开该组的连接), so
// they reconnect through the new node. Failures are logged, not reported:
// the switch itself succeeded.
func (s *Service) disconnectGroup(group string) {
	s.mu.Lock()
	on := s.state.settings.DisconnectOnSwitch
	keepLong := s.state.settings.Advanced.KeepLongConnsOnSwitch
	var ids []string
	if on {
		for _, c := range s.state.conns {
			if hasID(c.Chains, group) && ShouldCloseOnSwitch(c, keepLong) {
				ids = append(ids, c.ID)
			}
		}
	}
	s.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	defer cancel()
	closed := 0
	for _, id := range ids {
		if err := s.d.ctrl.CloseConnection(ctx, id); err != nil {
			s.alog.Errorf("close connection %s after switching %q: %v", id, group, err)
			continue
		}
		closed++
	}
	s.alog.Infof("closed %d connection(s) of %q after switching its node", closed, group)
}

// TestGroupDelay tests every node of group, nested groups' nodes included
// (a group shows its fastest node's delay), prioritizing the group's
// fixed/last-used/current node and direct hops first. A node that fails or
// times out shows 超时 rather than failing the action.
func (s *Service) TestGroupDelay(group string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	want := s.currentSelections()
	tier1, rest, found := s.prioritizedDelayNodes(want, group)
	if !found {
		return fmt.Errorf(i18n.T("没有找到代理组「%s」"), group)
	}
	return s.testAll(append(tier1, rest...))
}

// TestProxyDelay tests one node; for a group it tests all the group's
// nodes, since a group shows its fastest node's delay.
func (s *Service) TestProxyDelay(name string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.Lock()
	names := s.state.proxies.GroupNodes(name)
	s.mu.Unlock()
	if len(names) == 0 { // DIRECT / REJECT
		names = []string{name}
	}
	// A timeout is reported by the delay (超时), not as an action failure.
	return s.testAll(names)
}

func (s *Service) testAll(names []string) error {
	if !s.testNodes(names) {
		return ErrDelayTestsCancelled
	}
	return nil
}

// TestAllDelays tests every node, prioritizing the user's last-used node
// (and any dialer-proxy hops it depends on), then other groups' selected
// nodes, direct nodes, and finally remaining relay nodes. It returns
// ErrDelayTestsCancelled when the test ended before every node was done.
func (s *Service) TestAllDelays() error {
	if !s.running() {
		return errCoreNotRunning
	}
	want := s.currentSelections()
	tier1, rest, _ := s.prioritizedDelayNodes(want, "")
	return s.testAll(append(tier1, rest...))
}

const (
	autoDelayDefaultRetry       = 3 * time.Second
	autoDelayForegroundCooldown = 15 * time.Second
)

// autoDelayState coordinates background startup/foreground/network recovery
// delay checks without overlapping manual tests or leaking timers on shutdown.
type autoDelayState struct {
	enabled        atomic.Bool
	mu             sync.Mutex
	running        bool
	pendingReason  string
	gen            uint64
	retryTimer     *time.Timer
	lastForeground time.Time
	retryDelay     time.Duration // 0 uses autoDelayDefaultRetry; tests shorten it
}

func autoDelayPriority(reason string) int {
	switch reason {
	case "startup":
		return 4
	case "network":
		return 3
	case "retry":
		return 2
	case "foreground":
		return 1
	default:
		return 0
	}
}

func isTestableDelayNode(name string, p model.Proxy, byGroup map[string]model.ProxyGroup) bool {
	if name == "" || name == probeGroup || model.BuiltinProxy(name) || strings.HasPrefix(name, "LANFLOW-MITM-") {
		return false
	}
	if _, isGroup := byGroup[name]; isGroup {
		return false
	}
	if _, isGroupType := groupTypes[p.Type]; isGroupType {
		return false
	}
	return true
}

// prioritizedDelayNodes returns testable nodes ordered as:
//  1. tier1: the last-used/fixed/current leaf node (with its dialer-proxy
//     hops ordered direct-first ahead of it);
//  2. rest: other groups' preferred leaf nodes, then remaining direct nodes,
//     then remaining relay nodes (with any unadded dialer-proxy hops first).
//
// Caller must NOT hold Service.mu or Service.selMu.
func (s *Service) prioritizedDelayNodes(want map[string]string, onlyGroup string) (tier1, rest []string, foundGroup bool) {
	s.mu.Lock()
	snap := s.state.proxies.WithProviderNodes(s.state.pprovs)
	dialers := s.state.dialers
	mode := s.state.st.Mode
	if mode == "" {
		mode = s.state.settings.Mode
	}
	s.mu.Unlock()

	byGroup := groupIndex(snap)
	allowed := make(map[string]bool)
	var groupOrder []string
	if onlyGroup != "" {
		if _, ok := byGroup[onlyGroup]; !ok {
			return nil, nil, false
		}
		foundGroup = true
		for _, n := range snap.GroupNodes(onlyGroup) {
			if isTestableDelayNode(n, snap.Proxies[n], byGroup) && !allowed[n] {
				allowed[n] = true
				groupOrder = append(groupOrder, n)
			}
		}
	} else {
		foundGroup = true
		for n, p := range snap.Proxies {
			if isTestableDelayNode(n, p, byGroup) {
				allowed[n] = true
			}
		}
	}

	resolvePreferredLeaf := func(start string) string {
		cur := start
		visited := map[string]bool{}
		for i := 0; i < 16 && cur != "" && !visited[cur]; i++ {
			visited[cur] = true
			g, ok := byGroup[cur]
			if !ok {
				if allowed[cur] {
					return cur
				}
				return ""
			}
			var next string
			switch {
			case g.Fixed != "" && slices.Contains(g.All, g.Fixed):
				next = g.Fixed
			case (g.Type == model.GroupSelect || g.Name == "GLOBAL") && want[g.Name] != "" && slices.Contains(g.All, want[g.Name]):
				next = want[g.Name]
			case g.Now != "":
				next = g.Now
			}
			if next == "" {
				return ""
			}
			cur = next
		}
		return ""
	}

	// dialerChain returns dialer-proxy hops leading to node, ordered from the
	// outermost direct hop down to node itself.
	dialerChain := func(node string) []string {
		var rev []string
		visited := map[string]bool{}
		cur := node
		for i := 0; i < 16 && cur != "" && !visited[cur]; i++ {
			visited[cur] = true
			rev = append(rev, cur)
			d := dialers.dialerOf(cur, snap)
			if d == "" {
				break
			}
			if _, isGroup := byGroup[d]; isGroup {
				d = resolvePreferredLeaf(d)
			}
			if d == "" || !allowed[d] {
				break
			}
			cur = d
		}
		slices.Reverse(rev)
		return rev
	}

	seen := make(map[string]bool, len(allowed))
	addWithDialers := func(dst *[]string, node string) {
		for _, n := range dialerChain(node) {
			if allowed[n] && !seen[n] {
				seen[n] = true
				*dst = append(*dst, n)
			}
		}
	}

	primaryGroups := []string{snap.MainGroup, "GLOBAL"}
	if mode == model.ModeGlobal {
		primaryGroups = []string{"GLOBAL", snap.MainGroup}
	}
	if onlyGroup != "" {
		if leaf := resolvePreferredLeaf(onlyGroup); leaf != "" {
			addWithDialers(&tier1, leaf)
		} else {
			for _, pg := range primaryGroups {
				if pg == "" {
					continue
				}
				if leaf := resolvePreferredLeaf(pg); leaf != "" {
					addWithDialers(&tier1, leaf)
					break
				}
			}
		}
	} else {
		for _, pg := range primaryGroups {
			if pg == "" {
				continue
			}
			if leaf := resolvePreferredLeaf(pg); leaf != "" {
				addWithDialers(&tier1, leaf)
				break
			}
		}
	}

	var directRest, relayRest []string
	addRest := func(node string) {
		if !allowed[node] || seen[node] {
			return
		}
		for _, n := range dialerChain(node) {
			if !allowed[n] || seen[n] {
				continue
			}
			seen[n] = true
			if dialers.dialerOf(n, snap) == "" {
				directRest = append(directRest, n)
			} else {
				relayRest = append(relayRest, n)
			}
		}
	}

	if onlyGroup != "" {
		for _, n := range groupOrder {
			addRest(n)
		}
	} else {
		for _, g := range snap.Groups {
			if g.Hidden {
				continue
			}
			if leaf := resolvePreferredLeaf(g.Name); leaf != "" {
				addRest(leaf)
			}
		}
		if snap.MainGroup != "" {
			for _, n := range snap.GroupNodes(snap.MainGroup) {
				addRest(n)
			}
		}
		for _, g := range snap.Groups {
			for _, n := range snap.GroupNodes(g.Name) {
				addRest(n)
			}
		}
		var leftover []string
		for n := range allowed {
			if !seen[n] {
				leftover = append(leftover, n)
			}
		}
		sort.Strings(leftover)
		for _, n := range leftover {
			addRest(n)
		}
	}

	return tier1, append(directRest, relayRest...), true
}

func (s *Service) cancelAutoDelayRetry() {
	s.autoDelay.mu.Lock()
	s.autoDelay.gen++
	if s.autoDelay.retryTimer != nil {
		s.autoDelay.retryTimer.Stop()
		s.autoDelay.retryTimer = nil
	}
	s.autoDelay.mu.Unlock()
}

func (s *Service) scheduleAutoDelayCheck(reason string) {
	if !s.autoDelay.enabled.Load() || s.rootCtx.Err() != nil {
		return
	}
	s.autoDelay.mu.Lock()
	if s.autoDelay.running {
		if autoDelayPriority(reason) > autoDelayPriority(s.autoDelay.pendingReason) {
			s.autoDelay.pendingReason = reason
		}
		s.autoDelay.mu.Unlock()
		return
	}
	s.autoDelay.running = true
	s.autoDelay.pendingReason = ""
	s.autoDelay.mu.Unlock()
	s.goBackground(func() {
		cur := reason
		for {
			s.runAutoDelayCheck(cur)
			s.autoDelay.mu.Lock()
			next := s.autoDelay.pendingReason
			s.autoDelay.pendingReason = ""
			if next == "" || s.rootCtx.Err() != nil {
				s.autoDelay.running = false
				s.autoDelay.mu.Unlock()
				return
			}
			s.autoDelay.mu.Unlock()
			cur = next
		}
	})
}

func delayStats(snap model.ProxySnapshot, tier1, rest []string) (ok, timedOut, untested int, tier1Bad bool, pendingRest []string) {
	for _, n := range tier1 {
		d := snap.Proxies[n].Delay
		switch {
		case d > 0:
			ok++
		case d < 0:
			timedOut++
			tier1Bad = true
		default:
			untested++
			tier1Bad = true
		}
	}
	for _, n := range rest {
		d := snap.Proxies[n].Delay
		switch {
		case d > 0:
			ok++
		case d < 0:
			timedOut++
			pendingRest = append(pendingRest, n)
		default:
			untested++
			pendingRest = append(pendingRest, n)
		}
	}
	return ok, timedOut, untested, tier1Bad, pendingRest
}

func (s *Service) runAutoDelayCheck(reason string) {
	if s.rootCtx.Err() != nil {
		return
	}
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	busy := s.state.delayTests != nil
	sysProxyOn := s.state.st.SystemProxy
	tunOn := s.state.st.TUN
	s.mu.Unlock()
	if !running || busy {
		return
	}
	want := s.currentSelections()
	tier1, rest, _ := s.prioritizedDelayNodes(want, "")
	total := len(tier1) + len(rest)
	if total == 0 {
		return
	}
	snap := s.Proxies().WithProviderNodes(s.ProxyProviders())
	ok, timedOut, untested, tier1Bad, pendingRest := delayStats(snap, tier1, rest)

	var head, tail []string
	switch reason {
	case "startup":
		head = tier1
		if ok == 0 {
			tail = rest
		} else {
			tail = pendingRest
		}
	case "retry":
		if ok != 0 {
			return
		}
		head, tail = tier1, rest
	case "network":
		if ok == 0 {
			head, tail = tier1, rest
		} else if timedOut >= ok {
			head, tail = tier1, pendingRest
		} else if tier1Bad {
			head = tier1
		} else {
			return
		}
	case "foreground":
		now := s.d.now()
		s.autoDelay.mu.Lock()
		last := s.autoDelay.lastForeground
		s.autoDelay.mu.Unlock()
		if !last.IsZero() && now.Sub(last) < autoDelayForegroundCooldown {
			return
		}
		switch {
		case ok == 0:
			head, tail = tier1, rest
		case timedOut > 0 && timedOut >= ok:
			head, tail = tier1, pendingRest
		case !sysProxyOn && !tunOn && untested == total:
			head, tail = tier1, rest
		case !sysProxyOn && !tunOn && tier1Bad:
			head = tier1
		default:
			return
		}
		s.autoDelay.mu.Lock()
		s.autoDelay.lastForeground = now
		s.autoDelay.mu.Unlock()
	default:
		return
	}

	if len(head) == 0 && len(tail) == 0 {
		return
	}
	all := make([]string, 0, len(head)+len(tail))
	all = append(all, head...)
	all = append(all, tail...)
	complete := s.testNodesWithHead(all, len(head))
	if reason == "startup" && complete && s.running() && s.rootCtx.Err() == nil {
		after := s.Proxies().WithProviderNodes(s.ProxyProviders())
		if afterOK, _, _, _, _ := delayStats(after, tier1, rest); afterOK == 0 {
			s.autoDelay.mu.Lock()
			s.autoDelay.gen++
			gen := s.autoDelay.gen
			if s.autoDelay.retryTimer != nil {
				s.autoDelay.retryTimer.Stop()
			}
			delay := s.autoDelay.retryDelay
			if delay <= 0 {
				delay = autoDelayDefaultRetry
			}
			s.autoDelay.retryTimer = s.afterFunc(delay, func() {
				s.autoDelay.mu.Lock()
				match := s.autoDelay.gen == gen
				if match {
					s.autoDelay.retryTimer = nil
				}
				s.autoDelay.mu.Unlock()
				if match && s.running() {
					s.scheduleAutoDelayCheck("retry")
				}
			})
			s.autoDelay.mu.Unlock()
		}
	}
}

// ---- proxy providers (代理集合) ----

// refreshProxyProvidersCtx reloads GET /providers/proxies, bounded by
// parent (nil = rootCtx); it emits only when the providers changed, or
// whether they could be read (ProxySnapshot.ProvidersRead).
// 返回值用于确认本轮成员清单是否可用于判定固定节点已从订阅中消失。
func (s *Service) refreshProxyProvidersCtx(parent context.Context) bool {
	if !s.running() {
		return false
	}
	ctx, cancel := s.ctrlCtx(parent, ctrlTimeout)
	raw, err := s.d.ctrl.ProxyProviders(ctx)
	cancel()
	if err != nil {
		s.mu.Lock()
		changed := s.state.pprovsOK
		s.state.pprovsOK = false
		s.mu.Unlock()
		if changed {
			s.em.emit(TopicProxies)
		}
		return false
	}
	provs := make([]model.ProxyProvider, 0, len(raw))
	for name, p := range raw {
		mp := model.ProxyProvider{Name: name, VehicleType: p.VehicleType, TestURL: p.TestURL, UpdatedAt: p.UpdatedAt}
		for _, n := range p.Proxies {
			mp.Proxies = append(mp.Proxies, n.Name)
		}
		if si := p.SubscriptionInfo; si != nil {
			mp.Upload, mp.Download, mp.Total = si.Upload, si.Download, si.Total
			if si.Expire > 0 {
				mp.Expire = time.Unix(si.Expire, 0)
			}
		}
		provs = append(provs, mp)
	}
	sort.Slice(provs, func(i, j int) bool { return provs[i].Name < provs[j].Name })
	s.mu.Lock()
	changed := !s.state.pprovsOK || !proxyProvidersEqual(provs, s.state.pprovs)
	s.state.pprovs, s.state.pprovsOK = provs, true
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicProxies)
	}
	return true
}

// ownProvider reports whether p is none of the user's: the core lists as
// "Compatible" the configuration itself, under its reserved name, and what
// Lanflow's hidden group has (docs/exit-map.md §3.2).
func ownProvider(p model.ProxyProvider) bool {
	return strings.EqualFold(p.VehicleType, "Compatible") && (p.Name == "default" || p.Name == probeGroup)
}

// ProxyProviders returns the proxy-providers with their busy flags, without
// ownProvider's.
func (s *Service) ProxyProviders() []model.ProxyProvider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.ProxyProvider, 0, len(s.state.pprovs))
	for _, p := range s.state.pprovs {
		if ownProvider(p) {
			continue
		}
		p.Proxies = append([]string(nil), p.Proxies...)
		p.Updating = s.state.pprovBusy[p.Name] == "update"
		p.Checking = s.state.pprovBusy[p.Name] == "check"
		out = append(out, p)
	}
	return out
}

// setProviderBusy marks a provider's running action ("" clears it) and emits.
func (s *Service) setProviderBusy(name, action string) {
	s.mu.Lock()
	if s.state.pprovBusy == nil {
		s.state.pprovBusy = map[string]string{}
	}
	if action == "" {
		delete(s.state.pprovBusy, name)
	} else {
		s.state.pprovBusy[name] = action
	}
	s.mu.Unlock()
	s.em.emit(TopicProxies)
}

// hasProvider reports whether name is a known proxy-provider.
func (s *Service) hasProvider(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.state.pprovs {
		if p.Name == name {
			return true
		}
	}
	return false
}

// UpdateProxyProvider re-downloads provider name and reloads the proxies.
func (s *Service) UpdateProxyProvider(name string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	if !s.hasProvider(name) {
		return fmt.Errorf(i18n.T("没有找到代理集合「%s」"), name)
	}
	s.setProviderBusy(name, "update")
	defer s.setProviderBusy(name, "")
	ctx, cancel := s.svcCtx(fetchTimeout)
	err := s.d.ctrl.UpdateProxyProvider(ctx, name)
	cancel()
	s.refreshProxies()
	if err != nil {
		return fmt.Errorf(i18n.T("更新代理集合「%s」失败：%v"), name, err)
	}
	return nil
}

const providerUpdateConcurrency = 4

// UpdateAllProxyProviders re-downloads every updatable proxy provider in
// bounded parallel (4 workers) and refreshes the proxy snapshot once at end.
func (s *Service) UpdateAllProxyProviders() error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.RLock()
	var names []string
	for _, p := range s.state.pprovs {
		if strings.EqualFold(p.VehicleType, "Inline") || strings.EqualFold(p.VehicleType, "Compatible") {
			continue
		}
		names = append(names, p.Name)
	}
	s.mu.RUnlock()
	if len(names) == 0 {
		return nil
	}
	errs := make([]error, len(names))
	sem := make(chan struct{}, providerUpdateConcurrency)
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, name string) {
			defer wg.Done()
			defer func() { <-sem }()
			s.setProviderBusy(name, "update")
			defer s.setProviderBusy(name, "")
			ctx, cancel := s.svcCtx(fetchTimeout)
			errs[i] = s.d.ctrl.UpdateProxyProvider(ctx, name)
			cancel()
		}(i, name)
	}
	wg.Wait()
	s.refreshProxies()
	var failed []string
	for i, err := range errs {
		if err != nil {
			failed = append(failed, names[i])
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf(i18n.T("以下代理集合更新失败：%s"), strings.Join(failed, i18n.T("、")))
	}
	return nil
}

// HealthCheckProvider tests every member of provider name; the members show
// as testing until the kernel reports back, then their delays are reloaded.
func (s *Service) HealthCheckProvider(name string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.Lock()
	var members []string
	found := false
	for _, p := range s.state.pprovs {
		if p.Name == name {
			found = true
			members = append([]string(nil), p.Proxies...)
		}
	}
	s.mu.Unlock()
	if !found {
		return fmt.Errorf(i18n.T("没有找到代理集合「%s」"), name)
	}
	s.setProviderBusy(name, "check")
	defer s.setProviderBusy(name, "")
	s.setTesting(members, true)
	defer s.setTesting(members, false)
	_, delayTimeout := s.delayParams()
	ctx, cancel := s.svcCtx(fetchTimeout + delayTimeout)
	err := s.d.ctrl.HealthCheckProvider(ctx, name)
	cancel()
	s.refreshProxies()
	if err != nil {
		return fmt.Errorf(i18n.T("代理集合「%s」健康检查失败：%v"), name, err)
	}
	return nil
}

// SetMainGroup records the main group and recomputes the snapshot.
func (s *Service) SetMainGroup(group string) error {
	err := s.updateSettings(func(set *model.Settings) {
		set.MainGroup = group
		s.state.proxies = buildSnapshot(s.state.rawProxy, s.state.testing, group)
	})
	s.em.emit(TopicProxies, TopicSettings)
	s.rebuildRoutes()
	s.scheduleMainProbe()
	return err
}
