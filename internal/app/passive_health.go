package app

import (
	"sync"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
)

const (
	passiveFailThreshold = 4
	passiveFailWindow    = 30 * time.Second
	passiveCooldown      = 60 * time.Second
	passiveMinConnAge    = 300 * time.Millisecond
	passiveMaxNodes      = 256
	passiveMaxCandidates = 8
	passiveProbeParallel = 4
)

type passiveNodeState struct {
	fails      []time.Time
	lastHealed time.Time
}

// passiveHealth detects nodes that repeatedly drop proxy connections with zero
// transferred bytes and schedules targeted health checks / failovers.
//
// Its mutex is a leaf lock: never acquire Service.mu while holding mu.
type passiveHealth struct {
	mu    sync.Mutex
	nodes map[string]*passiveNodeState
}

func (p *passiveHealth) reset() {
	p.mu.Lock()
	p.nodes = nil
	p.mu.Unlock()
}

// observe records closed connections and returns nodes that crossed the stall
// threshold and are outside their cooldown window.
func (p *passiveHealth) observe(closed []model.Connection, now time.Time) []string {
	if len(closed) == 0 {
		return nil
	}
	var stalled []string
	for _, c := range closed {
		if c.IsInner() || c.CaptureReturn {
			continue
		}
		if c.Upload != 0 || c.Download != 0 {
			continue
		}
		if c.Start.IsZero() || now.Sub(c.Start) < passiveMinConnAge {
			continue
		}
		chains := c.Chains
		if c.CaptureLeg {
			if len(c.CaptureReturnChains) == 0 {
				continue // unpaired synthetic capture leg
			}
			chains = c.CaptureReturnChains
		}
		if len(chains) == 0 {
			continue
		}
		node := chains[len(chains)-1]
		if node == "" || isBuiltinPolicy(node) {
			continue
		}
		if p.recordLockedFree(node, now) {
			stalled = append(stalled, node)
		}
	}
	return stalled
}

func (p *passiveHealth) recordLockedFree(node string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.nodes == nil {
		p.nodes = make(map[string]*passiveNodeState)
	}
	if len(p.nodes) >= passiveMaxNodes {
		cutoff := now.Add(-passiveCooldown)
		for k, st := range p.nodes {
			if (len(st.fails) == 0 || st.fails[len(st.fails)-1].Before(cutoff)) && st.lastHealed.Before(cutoff) {
				delete(p.nodes, k)
			}
		}
	}
	st := p.nodes[node]
	if st == nil {
		st = &passiveNodeState{}
		p.nodes[node] = st
	}
	if !st.lastHealed.IsZero() && now.Sub(st.lastHealed) < passiveCooldown {
		return false
	}
	cutoff := now.Add(-passiveFailWindow)
	kept := st.fails[:0]
	for _, t := range st.fails {
		if !t.Before(cutoff) {
			kept = append(kept, t)
		}
	}
	st.fails = append(kept, now)
	if len(st.fails) > passiveFailThreshold {
		copy(st.fails, st.fails[len(st.fails)-passiveFailThreshold:])
		st.fails = st.fails[:passiveFailThreshold]
	}
	if len(st.fails) < passiveFailThreshold {
		return false
	}
	st.fails = st.fails[:0]
	st.lastHealed = now
	return true
}

// recordPassiveDelay records a background passive-health probe result without
// clearing or overwriting an active user-initiated delay test.
func (s *Service) recordPassiveDelay(name string, delay int) {
	s.mu.Lock()
	if s.state.testing[name] {
		s.mu.Unlock()
		return
	}
	if p, ok := s.state.rawProxy[name]; ok {
		const maxHistory = 8
		p.History = append(p.History, controller.DelayHistory{Time: s.d.now(), Delay: delay})
		if len(p.History) > maxHistory {
			p.History = append([]controller.DelayHistory(nil), p.History[len(p.History)-maxHistory:]...)
		}
		s.state.rawProxy[name] = p
	}
	pending := s.state.snapPending
	s.state.snapPending = true
	s.mu.Unlock()
	if !pending {
		s.afterFunc(coalesceWindow, s.flushSnapshot)
	}
}

func isBuiltinPolicy(name string) bool {
	switch name {
	case "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE":
		return true
	}
	return false
}

// healStalledNode probes a node flagged by passiveHealth. If it fails, it
// marks the node as timed out in the snapshot and triggers re-evaluation of
// unfixed url-test/fallback groups (or probes a few sibling candidates in
// select groups) without hijacking user-initiated delayTests state.
func (s *Service) healStalledNode(node string) {
	if !s.autoDelay.enabled.Load() || !s.running() || s.rootCtx.Err() != nil {
		return
	}
	s.mu.RLock()
	userTesting := s.state.testing[node]
	s.mu.RUnlock()
	if userTesting {
		return
	}
	delayURL, delayTimeout := s.delayParams()
	ctx, cancel := s.ctrlCtx(s.rootCtx, delayTimeout+5*time.Second)
	d, err := s.d.ctrl.ProxyDelay(ctx, node, delayURL, delayTimeout)
	cancel()
	if err == nil && d > 0 {
		s.recordPassiveDelay(node, d)
		return
	}

	s.alog.Warnf("passive health: node %q failed stall check, triggering group re-probe", node)
	s.recordPassiveDelay(node, 0)

	var autoGroups []string
	var candidates []string
	seenCand := map[string]bool{node: true}
	s.mu.RLock()
	for name, g := range s.state.rawProxy {
		if name == probeGroup || g.Now != node {
			continue
		}
		typ := groupTypes[g.Type]
		switch {
		case (typ == model.GroupURLTest || typ == model.GroupFallback) && g.Fixed == "":
			autoGroups = append(autoGroups, name)
		case typ == model.GroupSelect:
			for _, m := range g.All {
				if len(candidates) >= passiveMaxCandidates {
					break
				}
				if seenCand[m] || m == probeGroup || isBuiltinPolicy(m) || s.state.testing[m] {
					continue
				}
				seenCand[m] = true
				candidates = append(candidates, m)
			}
		}
	}
	s.mu.RUnlock()

	for _, group := range autoGroups {
		if !s.running() || s.rootCtx.Err() != nil {
			return
		}
		gctx, gcancel := s.ctrlCtx(s.rootCtx, delayTimeout+5*time.Second)
		_, _ = s.d.ctrl.GroupDelay(gctx, group, delayURL, delayTimeout)
		gcancel()
	}

	if len(candidates) > 0 && s.running() && s.rootCtx.Err() == nil {
		sem := make(chan struct{}, passiveProbeParallel)
		var wg sync.WaitGroup
		for _, cand := range candidates {
			if s.rootCtx.Err() != nil {
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				defer func() { <-sem }()
				cctx, ccancel := s.ctrlCtx(s.rootCtx, delayTimeout+5*time.Second)
				cd, cerr := s.d.ctrl.ProxyDelay(cctx, name, delayURL, delayTimeout)
				ccancel()
				if cerr != nil || cd <= 0 {
					cd = 0
				}
				s.recordPassiveDelay(name, cd)
			}(cand)
		}
		wg.Wait()
	}
	s.flushSnapshot()
	if len(autoGroups) > 0 {
		s.refreshProxies()
	}
}
