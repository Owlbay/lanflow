package app

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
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
	s.cleanStaleFixed(parent, raw)
	s.mu.Lock()
	s.state.rawProxy = raw
	snap := buildSnapshot(raw, s.state.testing, s.state.settings.MainGroup)
	changed := !proxySnapshotEqual(snap, s.state.proxies)
	countChanged := visibleGroupCount(snap.Groups) != visibleGroupCount(s.state.proxies.Groups)
	s.state.proxies = snap
	s.state.snapPending = false
	s.pruneStaleFixedTriedLocked(raw)
	fallbackNotices := s.collectFixedFallbackNoticesLocked(snap)
	s.mu.Unlock()
	for _, n := range fallbackNotices {
		s.notify(n)
	}
	if changed {
		if countChanged {
			s.em.emit(TopicProxies, TopicStatus)
		} else {
			s.em.emit(TopicProxies)
		}
	}
	s.refreshProxyProvidersCtx(parent)
	if changed {
		s.rebuildRoutes()
	}
}

// hasLoadedMembers 判断代理组是否已加载出除占位兜底（COMPATIBLE）之外的实际成员，
// 避免 proxy-provider 尚未拉取完成时误把合法的固定节点当成已删除而清理掉。
func hasLoadedMembers(all []string) bool {
	for _, m := range all {
		if m != "" && m != "COMPATIBLE" && m != probeGroup {
			return true
		}
	}
	return false
}

// cleanStaleFixed 检查内核回报的 url-test / fallback 分组中是否有已不在成员列表里的固定节点，
// 若存在则顺手调用 UnfixProxy 清理内核 cache.db，避免后续同名节点重新出现时意外恢复固定。
func (s *Service) cleanStaleFixed(parent context.Context, raw map[string]controller.Proxy) {
	var stale []string
	for name, p := range raw {
		if name == probeGroup || p.Fixed == "" {
			continue
		}
		gt := groupTypes[p.Type]
		if gt != model.GroupURLTest && gt != model.GroupFallback {
			continue
		}
		if !hasLoadedMembers(p.All) {
			continue
		}
		if !slices.Contains(p.All, p.Fixed) {
			stale = append(stale, name)
		}
	}
	if len(stale) == 0 {
		return
	}
	sort.Strings(stale)
	for _, name := range stale {
		fixedVal := raw[name].Fixed
		s.mu.Lock()
		if s.state.staleFixedTried == nil {
			s.state.staleFixedTried = map[string]string{}
		}
		alreadyTried := s.state.staleFixedTried[name] == fixedVal
		if !alreadyTried {
			s.state.staleFixedTried[name] = fixedVal
		}
		s.mu.Unlock()
		if alreadyTried {
			continue
		}
		ctx, cancel := s.ctrlCtx(parent, ctrlTimeout)
		err := s.d.ctrl.UnfixProxy(ctx, name)
		cancel()
		if err != nil {
			s.alog.Warnf("clear stale fixed proxy of %q: %v", name, err)
			continue
		}
		p := raw[name]
		p.Fixed = ""
		raw[name] = p
		s.alog.Infof("cleared stale fixed proxy %q of %q", fixedVal, name)
	}
}

// pruneStaleFixedTriedLocked 清除已不再处于失效固定状态的去重记录，
// 保证未来再次出现同名失效固定节点时仍能触发清理。
func (s *Service) pruneStaleFixedTriedLocked(raw map[string]controller.Proxy) {
	for name, tried := range s.state.staleFixedTried {
		p, ok := raw[name]
		if !ok || p.Fixed == "" || p.Fixed != tried || !hasLoadedMembers(p.All) || slices.Contains(p.All, p.Fixed) {
			delete(s.state.staleFixedTried, name)
		}
	}
}

// collectFixedFallbackNoticesLocked 检测自动选择分组的固定节点是否因不可用而回退到其他节点，
// 仅在状态首次进入回退（或固定目标变化）时生成应用内 Toast 提醒，避免轮询重复刷屏。
func (s *Service) collectFixedFallbackNoticesLocked(snap model.ProxySnapshot) []Notice {
	var notices []Notice
	seen := make(map[string]bool, len(snap.Groups))
	for _, g := range snap.Groups {
		if !g.CanFix() || g.Hidden {
			continue
		}
		seen[g.Name] = true
		if g.Fixed != "" && g.Now != "" && g.Fixed != g.Now {
			if s.state.fixedFallbackNotified == nil {
				s.state.fixedFallbackNotified = map[string]string{}
			}
			if s.state.fixedFallbackNotified[g.Name] != g.Fixed {
				s.state.fixedFallbackNotified[g.Name] = g.Fixed
				notices = append(notices, Notice{
					Kind:   "toast",
					Title:  i18n.Tf("「%s」固定节点不可用", g.Name),
					Detail: i18n.Tf("已固定节点「%s」当前不可用，暂自动回退到「%s」。", g.Fixed, g.Now),
				})
			}
		} else {
			delete(s.state.fixedFallbackNotified, g.Name)
		}
	}
	for name := range s.state.fixedFallbackNotified {
		if !seen[name] {
			delete(s.state.fixedFallbackNotified, name)
		}
	}
	return notices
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
// at most one redraw per coalesceWindow. It returns when every node is done.
func (s *Service) testNodes(names []string) {
	if len(names) == 0 {
		return
	}
	s.setTesting(names, true)
	delayURL, delayTimeout := s.delayParams()
	sem := make(chan struct{}, delayConcurrency)
	var wg sync.WaitGroup
	for _, n := range names {
		wg.Add(1)
		sem <- struct{}{}
		go func(n string) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := s.svcCtx(delayTimeout + 5*time.Second)
			d, err := s.d.ctrl.ProxyDelay(ctx, n, delayURL, delayTimeout)
			cancel()
			if err != nil || d <= 0 {
				d = 0 // Mihomo records a failed test as delay 0; buildSnapshot shows it as 超时
			}
			s.finishDelay(n, d)
		}(n)
	}
	wg.Wait()
	s.flushSnapshot() // the last results, before the refresh below confirms them
	s.refreshProxies()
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

// disconnectGroup closes the active connections going through group when
// Settings.DisconnectOnSwitch asks for it (切换节点时断开该组的连接), so
// they reconnect through the new node. Failures are logged, not reported:
// the switch itself succeeded.
func (s *Service) disconnectGroup(group string) {
	s.mu.Lock()
	on := s.state.settings.DisconnectOnSwitch
	var ids []string
	if on {
		for _, c := range s.state.conns {
			if hasID(c.Chains, group) {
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
// (a group shows its fastest node's delay), one by one, so results appear
// progressively; it returns when all are done. A node that fails or times
// out shows 超时 rather than failing the action.
func (s *Service) TestGroupDelay(group string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.Lock()
	var members []string
	found := false
	for _, g := range s.state.proxies.Groups {
		if g.Name == group {
			found = true
			members = s.state.proxies.GroupNodes(group)
		}
	}
	s.mu.Unlock()
	if !found {
		return fmt.Errorf(i18n.T("没有找到代理组「%s」"), group)
	}
	s.testNodes(members)
	return nil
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
	s.testNodes(names)
	return nil
}

// TestAllDelays tests every node, one by one, in snapshot order.
func (s *Service) TestAllDelays() error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.Lock()
	var names []string
	for n, p := range s.state.proxies.Proxies {
		if _, isGroup := groupTypes[p.Type]; !isGroup && n != "DIRECT" && n != "REJECT" {
			names = append(names, n)
		}
	}
	s.mu.Unlock()
	sort.Strings(names)
	s.testNodes(names)
	return nil
}

// ---- proxy providers (代理集合) ----

// refreshProxyProvidersCtx reloads GET /providers/proxies, bounded by
// parent (nil = rootCtx); it emits only when the providers changed.
func (s *Service) refreshProxyProvidersCtx(parent context.Context) {
	if !s.running() {
		return
	}
	ctx, cancel := s.ctrlCtx(parent, ctrlTimeout)
	raw, err := s.d.ctrl.ProxyProviders(ctx)
	cancel()
	if err != nil {
		return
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
	changed := !proxyProvidersEqual(provs, s.state.pprovs)
	s.state.pprovs = provs
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicProxies)
	}
}

// ProxyProviders returns the proxy-providers with their busy flags.
func (s *Service) ProxyProviders() []model.ProxyProvider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.ProxyProvider, len(s.state.pprovs))
	for i, p := range s.state.pprovs {
		p.Proxies = append([]string(nil), p.Proxies...)
		p.Updating = s.state.pprovBusy[p.Name] == "update"
		p.Checking = s.state.pprovBusy[p.Name] == "check"
		out[i] = p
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
