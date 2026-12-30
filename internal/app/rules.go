package app

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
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

const (
	testRuleWait = 3 * time.Second
	testRulePoll = 200 * time.Millisecond
	ruleHitKeep  = 64
)

type ruleHitEntry struct {
	ver  uint64
	hits []model.RuleHitDelta
}

// customRuleTypes are the rule types users may add.
var customRuleTypes = map[string]bool{
	"DOMAIN-SUFFIX": true, "DOMAIN": true, "DOMAIN-KEYWORD": true, "IP-CIDR": true, "PROCESS-NAME": true,
}

// mapRules converts GET /rules; ids says which positions hold custom rules.
func mapRules(raw []controller.Rule, ids ruleIDs) []model.Rule {
	out := make([]model.Rule, 0, len(raw))
	for i, r := range raw {
		idx := r.Index
		if idx == 0 && i > 0 {
			idx = i // older cores do not report index
		}
		id := ids[idx]
		m := model.Rule{Index: idx, Type: r.Type, Payload: r.Payload, Proxy: r.Proxy, Size: r.Size, Custom: id != "", CustomID: id}
		if r.Size == 0 {
			m.Size = -1
		}
		if r.Extra != nil {
			m.Disabled = r.Extra.Disabled
			m.HitCount = int64(r.Extra.HitCount)
			m.HitAt = r.Extra.HitAt
		}
		out = append(out, m)
	}
	return out
}

// rulesSyncWait bounds how long FreshRules waits for the core.
const rulesSyncWait = 3 * time.Second

// refreshRules reloads GET /rules: TopicRules when the rules changed,
// TopicRuleHits when only their hit counts did. It runs after every config
// change and on demand (Rules, RefreshRules, FreshRules): a long rule list is
// not worth fetching every 10 s while nobody looks at it.
//
// An answer is dropped when a newer one is there already, or when the core
// was given another config since it was asked (holdRuleFetchesLocked): it
// would put the old list back, or mark the new one with the old positions.
func (s *Service) refreshRules() {
	s.mu.Lock()
	if s.state.st.Core != model.CoreRunning {
		s.mu.Unlock()
		return
	}
	s.state.rulesSeq++
	seq, ids := s.state.rulesSeq, s.state.ruleIDs
	s.mu.Unlock()
	ctx, cancel := s.svcCtx(ctrlTimeout)
	raw, err := s.d.ctrl.Rules(ctx)
	cancel()
	if err != nil {
		return
	}
	rules := mapRules(raw, ids)
	s.mu.Lock()
	if seq <= s.state.rulesFloor || s.state.st.Core != model.CoreRunning {
		s.mu.Unlock()
		return
	}
	s.state.rulesFloor = seq
	changed := !runtimeRulesEqual(rules, s.state.rules)
	hits := !changed && !runtimeHitsEqual(rules, s.state.rules)
	countChanged := len(rules) != len(s.state.rules)
	if changed {
		s.state.rulesVer++
		s.state.rulesFullVer = s.state.rulesVer
		s.state.rulesHits = nil
	} else if hits {
		var deltas []model.RuleHitDelta
		for i := range rules {
			old := s.state.rules[i]
			cur := rules[i]
			if cur.HitCount != old.HitCount || !cur.HitAt.Equal(old.HitAt) {
				var ns int64
				if !cur.HitAt.IsZero() {
					ns = cur.HitAt.UnixNano()
				}
				deltas = append(deltas, model.RuleHitDelta{Index: cur.Index, HitCount: cur.HitCount, HitAt: ns})
			}
		}
		if len(deltas) > 0 {
			s.state.rulesVer++
			s.state.rulesHits = append(s.state.rulesHits, ruleHitEntry{ver: s.state.rulesVer, hits: deltas})
			if len(s.state.rulesHits) > ruleHitKeep {
				s.state.rulesHits = append([]ruleHitEntry(nil), s.state.rulesHits[len(s.state.rulesHits)-ruleHitKeep:]...)
			}
		}
	}
	s.state.rules = rules
	s.state.rulesAt = s.d.now()
	s.mu.Unlock()
	switch {
	case countChanged:
		s.em.emit(TopicRules, TopicStatus)
	case changed:
		s.em.emit(TopicRules)
	case hits:
		s.em.emit(TopicRuleHits)
	}
}

// RulesSince returns the full rules list when since is 0, stale, or the rule
// structure changed, or sparse hit-count deltas when only hits updated.
func (s *Service) RulesSince(since uint64) model.RuleDelta {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshRulesIfStaleLocked()
	cur := s.state.rulesVer
	if since == 0 || since < s.state.rulesFullVer || since > cur {
		return model.RuleDelta{Cursor: cur, Full: true, Rules: append([]model.Rule(nil), s.state.rules...)}
	}
	if since == cur {
		return model.RuleDelta{Cursor: cur}
	}
	if len(s.state.rulesHits) == 0 || s.state.rulesHits[0].ver > since+1 {
		return model.RuleDelta{Cursor: cur, Full: true, Rules: append([]model.Rule(nil), s.state.rules...)}
	}
	merged := make(map[int]model.RuleHitDelta)
	for _, e := range s.state.rulesHits {
		if e.ver <= since {
			continue
		}
		for _, h := range e.hits {
			merged[h.Index] = h
		}
	}
	out := make([]model.RuleHitDelta, 0, len(merged))
	for _, h := range merged {
		out = append(out, h)
	}
	return model.RuleDelta{Cursor: cur, Hits: out}
}

// holdRuleFetchesLocked discards the answers to every GET /rules, those sent
// from now on too, while the core is given another config: which one answers
// is not known. Only setRunningRulesLocked ends it. Call with mu held.
func (s *Service) holdRuleFetchesLocked() { s.state.rulesFloor = math.MaxUint64 }

// dropRuleFetchesLocked discards the answers to every GET /rules sent so far
// and makes the list due for a refresh. It leaves holdRuleFetchesLocked in
// force, as a rule may be disabled while the core loads. Call with mu held.
func (s *Service) dropRuleFetchesLocked() {
	if s.state.rulesFloor != math.MaxUint64 {
		s.state.rulesFloor = s.state.rulesSeq
	}
	s.state.rulesAt = time.Time{}
}

// refreshRulesIfStaleLocked starts a background refreshRules when the
// rules (hit counts) are older than refreshInterval; call with mu held. The
// channel is closed when the refresh ends, nil when none is needed.
func (s *Service) refreshRulesIfStaleLocked() <-chan struct{} {
	if s.d.now().Sub(s.state.rulesAt) < refreshInterval {
		return nil
	}
	return s.startRulesRefreshLocked()
}

// startRulesRefreshLocked starts a background refreshRules, or joins the one
// that runs; nil when the core does not run. Call with mu held.
func (s *Service) startRulesRefreshLocked() <-chan struct{} {
	if s.state.st.Core != model.CoreRunning {
		return nil
	}
	if s.state.rulesBusy != nil {
		return s.state.rulesBusy
	}
	done := make(chan struct{})
	s.state.rulesBusy = done
	s.goBackground(func() {
		defer func() {
			s.mu.Lock()
			s.state.rulesBusy = nil
			s.mu.Unlock()
			close(done)
		}()
		s.refreshRules()
	})
	return done
}

// RefreshRules fetches the rules' hit counts in the background, once however
// often it is called meanwhile; the changes arrive as TopicRules /
// TopicRuleHits. The rules page calls it while it is shown.
func (s *Service) RefreshRules() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startRulesRefreshLocked()
}

// FreshRules is Rules for a caller that reads once and does not wait for
// events (the local interface, for agents and the command line): a list
// older than refreshInterval is fetched first. When the core does not answer
// in time the list is the one at hand.
func (s *Service) FreshRules() []model.Rule {
	s.mu.Lock()
	done := s.refreshRulesIfStaleLocked()
	s.mu.Unlock()
	if done != nil {
		t := time.NewTimer(rulesSyncWait)
		select {
		case <-done:
		case <-t.C:
		case <-s.rootCtx.Done():
		}
		t.Stop()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Rule(nil), s.state.rules...)
}

// refreshProviders reloads GET /providers/rules.
func (s *Service) refreshProviders() {
	if !s.running() {
		return
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	raw, err := s.d.ctrl.RuleProviders(ctx)
	cancel()
	if err != nil {
		return
	}
	provs := make([]model.RuleProvider, 0, len(raw))
	for name, p := range raw {
		provs = append(provs, model.RuleProvider{Name: name, Behavior: p.Behavior, Format: p.Format, Count: p.RuleCount, VehicleType: p.VehicleType, UpdatedAt: p.UpdatedAt})
	}
	sort.Slice(provs, func(i, j int) bool { return provs[i].Name < provs[j].Name })
	s.mu.Lock()
	changed := !ruleProvidersEqual(provs, s.state.provs)
	s.state.provs = provs
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicRules)
	}
}

// runtimeRulesEqual reports whether a and b are the same rules, disabled
// alike; the hit counts are runtimeHitsEqual's.
func runtimeRulesEqual(a, b []model.Rule) bool {
	return slices.EqualFunc(a, b, func(x, y model.Rule) bool {
		return x.Index == y.Index && x.Type == y.Type && x.Payload == y.Payload &&
			x.Proxy == y.Proxy && x.Size == y.Size && x.Disabled == y.Disabled &&
			x.CustomID == y.CustomID
	})
}

// runtimeHitsEqual compares the hit counts of two lists of the same rules.
func runtimeHitsEqual(a, b []model.Rule) bool {
	return slices.EqualFunc(a, b, func(x, y model.Rule) bool {
		return x.HitCount == y.HitCount && x.HitAt.Equal(y.HitAt)
	})
}

func ruleProvidersEqual(a, b []model.RuleProvider) bool {
	return slices.EqualFunc(a, b, func(x, y model.RuleProvider) bool {
		return x.Name == y.Name && x.Behavior == y.Behavior && x.Format == y.Format &&
			x.Count == y.Count && x.VehicleType == y.VehicleType && x.Updating == y.Updating &&
			x.UpdatedAt.Equal(y.UpdatedAt)
	})
}

// validateCustomRule checks a rule from the configuration another device
// synced, from a data pack or from a file about to be imported. It refuses only what the core
// could not load and leaves the content as it is written (a single IP gets
// the prefix length the core needs): other devices have the same text, and a
// rule an earlier version saved must not stop the whole configuration. What
// the user saves goes through NormalizeCustomRule.
func validateCustomRule(r model.CustomRule) (model.CustomRule, error) {
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	r.Payload = strings.TrimSpace(r.Payload)
	r.Target = strings.TrimSpace(r.Target)
	if !customRuleTypes[r.Type] {
		return r, fmt.Errorf(i18n.T("不支持的规则类型「%s」"), r.Type)
	}
	if r.Payload == "" {
		return r, errors.New(i18n.T("规则内容不能为空。"))
	}
	if strings.ContainsAny(r.Payload, ", \t\n") {
		return r, errors.New(i18n.T("规则内容不能包含逗号或空格。"))
	}
	if r.Type == "IP-CIDR" {
		if _, _, err := net.ParseCIDR(r.Payload); err != nil {
			if ip := net.ParseIP(r.Payload); ip != nil {
				if ip.To4() != nil {
					r.Payload += "/32"
				} else {
					r.Payload += "/128"
				}
			} else {
				return r, errors.New(i18n.T("IP 段格式错误，例如 192.168.1.0/24。"))
			}
		}
	}
	if r.Target == "" {
		return r, errors.New(i18n.T("请选择规则的走向。"))
	}
	return r, nil
}

// SaveCustomRule adds (empty ID, placed first) or updates a custom rule,
// then recomposes and reloads. The content is stored as NormalizeCustomRule
// writes it. On failure the previous rules are restored.
func (s *Service) SaveCustomRule(r model.CustomRule) (model.CustomRule, error) {
	r, err := NormalizeCustomRule(r)
	if err != nil {
		return r, err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.d.store.CustomRules()
	rules := append([]model.CustomRule(nil), old...)
	if r.ID == "" {
		rules = append([]model.CustomRule{r}, rules...)
	} else {
		found := false
		for i := range rules {
			if rules[i].ID == r.ID {
				rules[i] = r
				found = true
			}
		}
		if !found {
			rules = append([]model.CustomRule{r}, rules...)
		}
	}
	saved, err := s.applyCustomRules(old, rules)
	if err != nil {
		return r, err
	}
	for _, c := range saved {
		if c.Type == r.Type && c.Payload == r.Payload && c.Target == r.Target && (r.ID == "" || c.ID == r.ID) {
			return c, nil
		}
	}
	return r, nil
}

// applyCustomRules stores rules, recomposes and reloads; it restores old on failure.
func (s *Service) applyCustomRules(old, rules []model.CustomRule) ([]model.CustomRule, error) {
	saved, err := s.d.store.SetCustomRules(rules)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("保存自定义规则失败：%v"), err)
	}
	s.refreshStore(TopicRules)
	if err := s.reloadLocked(); err != nil {
		_, _ = s.d.store.SetCustomRules(old)
		s.refreshStore(TopicRules)
		return nil, heldOr(err, fmt.Errorf(i18n.T("规则已撤销：%v"), err))
	}
	return saved, nil
}

// RestoreCustomRules puts back a list of rules that was in force before, with
// the IDs, the order and the content it had: nothing is checked or rewritten,
// or taking a write back would change rules it did not touch. It does nothing
// when the rules are the same already. It is for undo (internal/rpc) and not
// part of API: no client can store unchecked rules with it. On failure the
// present rules stay.
func (s *Service) RestoreCustomRules(rules []model.CustomRule) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.d.store.CustomRules()
	if slices.Equal(old, rules) {
		return nil
	}
	_, err := s.applyCustomRules(old, rules)
	return err
}

// DeleteCustomRule removes a custom rule.
func (s *Service) DeleteCustomRule(id string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.d.store.CustomRules()
	rules := make([]model.CustomRule, 0, len(old))
	for _, r := range old {
		if r.ID != id {
			rules = append(rules, r)
		}
	}
	if len(rules) == len(old) {
		return nil
	}
	_, err := s.applyCustomRules(old, rules)
	return err
}

// MoveCustomRule moves a rule by delta positions (-1 = up).
func (s *Service) MoveCustomRule(id string, delta int) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.d.store.CustomRules()
	rules := append([]model.CustomRule(nil), old...)
	idx := -1
	for i, r := range rules {
		if r.ID == id {
			idx = i
		}
	}
	if idx < 0 || delta == 0 {
		return nil
	}
	to := idx + delta
	if to < 0 {
		to = 0
	}
	if to >= len(rules) {
		to = len(rules) - 1
	}
	if to == idx {
		return nil
	}
	r := rules[idx]
	rules = append(rules[:idx], rules[idx+1:]...)
	rules = append(rules[:to], append([]model.CustomRule{r}, rules[to:]...)...)
	_, err := s.applyCustomRules(old, rules)
	return err
}

// SetRuleDisabled temporarily disables a runtime rule (until the next reload).
func (s *Service) SetRuleDisabled(index int, disabled bool) error {
	if !s.running() {
		return errCoreNotRunning
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	err := s.d.ctrl.DisableRules(ctx, map[int]bool{index: disabled})
	cancel()
	if err != nil {
		return fmt.Errorf(i18n.T("停用规则失败：%v"), err)
	}
	s.mu.Lock()
	s.dropRuleFetchesLocked() // they may still say the rule is as before
	s.mu.Unlock()
	s.refreshRules()
	return nil
}

// UpdateRuleProvider re-downloads a rule provider.
func (s *Service) UpdateRuleProvider(name string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.Lock()
	s.state.provUpdating[name] = true
	s.mu.Unlock()
	s.em.emit(TopicRules)
	defer func() {
		s.mu.Lock()
		delete(s.state.provUpdating, name)
		s.mu.Unlock()
		s.em.emit(TopicRules)
	}()
	ctx, cancel := s.svcCtx(fetchTimeout)
	err := s.d.ctrl.UpdateRuleProvider(ctx, name)
	cancel()
	s.refreshProviders()
	if err != nil {
		return fmt.Errorf(i18n.T("更新规则集「%s」失败：%v"), name, err)
	}
	return nil
}

// UpdateAllRuleProviders re-downloads every updatable rule provider in bounded
// parallel (4 workers) and refreshes the rule providers snapshot once at end.
func (s *Service) UpdateAllRuleProviders() error {
	if !s.running() {
		return errCoreNotRunning
	}
	s.mu.RLock()
	var names []string
	for _, p := range s.state.provs {
		if strings.EqualFold(p.VehicleType, "Inline") {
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
			s.mu.Lock()
			if s.state.provUpdating == nil {
				s.state.provUpdating = map[string]bool{}
			}
			s.state.provUpdating[name] = true
			s.mu.Unlock()
			s.em.emit(TopicRules)
			defer func() {
				s.mu.Lock()
				delete(s.state.provUpdating, name)
				s.mu.Unlock()
				s.em.emit(TopicRules)
			}()
			ctx, cancel := s.svcCtx(fetchTimeout)
			errs[i] = s.d.ctrl.UpdateRuleProvider(ctx, name)
			cancel()
		}(i, name)
	}
	wg.Wait()
	s.refreshProviders()
	var failed []string
	for i, err := range errs {
		if err != nil {
			failed = append(failed, names[i])
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf(i18n.T("以下规则集更新失败：%s"), strings.Join(failed, i18n.T("、")))
	}
	return nil
}

// testTarget splits user input into the host to match, as canonicalHost
// writes it, and a URL to request.
func testTarget(input string) (host, reqURL string, err error) {
	in := strings.TrimSpace(input)
	if in == "" {
		return "", "", errors.New(i18n.T("请输入域名或 IP 地址。"))
	}
	if a, err := netip.ParseAddr(trimBrackets(in)); err == nil && a.Is6() && a.Zone() == "" {
		in = "[" + a.String() + "]" // the brackets are optional
	}
	if !strings.Contains(in, "://") {
		in = "https://" + in
	}
	u, err := url.Parse(in)
	if err == nil {
		host, err = canonicalHost(u.Hostname())
	}
	if err != nil {
		return "", "", errors.New(i18n.T("地址格式不正确，例如 www.google.com 或 1.1.1.1。"))
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	scheme := "https"
	if port == "80" || u.Scheme == "http" {
		scheme = "http"
	}
	reqURL = scheme + "://" + net.JoinHostPort(host, port) + "/"
	return host, reqURL, nil
}

// TestRule sends one request for host through the core and reads back
// which rule the resulting connection matched. The core counted the request
// either way, so the rules are fetched again afterwards.
func (s *Service) TestRule(input string) (model.RuleMatch, error) {
	host, reqURL, err := testTarget(input)
	if err != nil {
		return model.RuleMatch{}, err
	}
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	port := s.state.settings.MixedPort
	s.mu.Unlock()
	if !running {
		return model.RuleMatch{}, errCoreNotRunning
	}
	defer s.goBackground(s.refreshRules)
	started := s.d.now()
	wait := testRuleWait
	if iv := 2*s.connInterval() + time.Second; iv > wait {
		wait = iv // the window is in the background: the stream is slower
	}
	reqCtx, reqCancel := s.svcCtx(wait)
	defer reqCancel()
	client := s.d.httpVia(port, wait)
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, reqURL, nil)
		if err != nil {
			return
		}
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	// The connections stream already reports every connection each
	// second (connInterval): watch its state instead of asking the core
	// for the whole list five times a second.
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		time.Sleep(testRulePoll)
		s.mu.Lock()
		found, open := pickTestConnState(s.state.conns, &s.state.closed, host, started)
		var m model.Connection
		var rules []model.Rule // replaced as a whole, never changed in place
		if found != nil {
			m = *found
			m.Chains = append([]string(nil), found.Chains...)
			rules = s.state.rules
		}
		s.mu.Unlock()
		if found == nil {
			continue
		}
		reqCancel()
		if open {
			ctx, cancel := s.svcCtx(ctrlTimeout)
			_ = s.d.ctrl.CloseConnection(ctx, m.ID)
			cancel()
		}
		return matchFrom(m.Rule, m.RulePayload, m.Chains, host, rules), nil
	}
	reqCancel()
	<-done
	return model.RuleMatch{}, errors.New(i18n.T("3 秒内没有在连接列表中看到这次请求，无法得知命中的规则。请检查内核是否正常，然后重试。"))
}

// pickTestConnState returns the newest connection to host started after
// since, among the open connections (open = true) or else the closed ring.
// host is a canonicalHost; the core reports the hosts as they were requested.
// Call with mu held; the result points into state.
func pickTestConnState(conns []model.Connection, closed *ring[model.Connection], host string, since time.Time) (best *model.Connection, open bool) {
	match := func(c *model.Connection) bool {
		return !c.Start.Before(since.Add(-time.Second)) && (hostKey(connHost(c.Host)) == host || hostKey(c.DstIP) == host)
	}
	for i := range conns {
		if c := &conns[i]; match(c) && (best == nil || c.Start.After(best.Start)) {
			best = c
		}
	}
	if best != nil {
		return best, true
	}
	for i := closed.Len() - 1; i >= 0; i-- { // newest closed first
		c := closed.At(i)
		if match(&c) {
			return &c, false
		}
	}
	return nil, false
}

func connHost(hostPort string) string {
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		return h
	}
	return hostPort
}

// matchFrom builds the RuleMatch from a connection's rule fields and chain.
// The core names the rule by type and content only, and several rules may
// have the same: a disabled one cannot have matched, and one whose policy is
// the outermost of the chain is the likelier (the first may have been passed
// over, e.g. for no-resolve); see pickRule.
func matchFrom(ruleType, payload string, chains []string, host string, rules []model.Rule) model.RuleMatch {
	m := model.RuleMatch{Host: host, RuleIndex: -1, Chain: append([]string(nil), chains...)}
	if len(chains) > 0 {
		m.Policy = chains[0]
	}
	if payload != "" {
		m.Rule = ruleType + "," + payload
	} else {
		m.Rule = ruleType
	}
	if r := pickRule(ruleType, payload, m.Policy, rules); r != nil {
		m.RuleIndex = r.Index
		m.Custom, m.CustomID = r.Custom, r.CustomID
		m.Rule = r.Type + "," + r.Payload
		if r.Payload == "" {
			m.Rule = r.Type
		}
	}
	return m
}

// pickRule finds the rule of that type and content that matched: the first
// enabled one going to policy, else the first enabled one (a sub-rule's
// policy is not in the chain), else the first (the list may be older than
// the request); nil when there is none.
func pickRule(ruleType, payload, policy string, rules []model.Rule) *model.Rule {
	var enabled, first *model.Rule
	for i := range rules {
		r := &rules[i]
		if !strings.EqualFold(r.Type, ruleType) || r.Payload != payload {
			continue
		}
		if first == nil {
			first = r
		}
		if r.Disabled {
			continue
		}
		if policy != "" && r.Proxy == policy {
			return r
		}
		if enabled == nil {
			enabled = r
		}
	}
	if enabled != nil {
		return enabled
	}
	return first
}
