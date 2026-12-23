package app

import (
	"context"
	"net/http"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

// 三轮复测 of the 检测 page: the same exit measured three times, to see
// whether its address changes. Each round is a small run of its own: it
// waits for the probe group, chooses the path anew, asks Cloudflare (ipify
// when that fails) over a new connection and lets the group go. Between two
// rounds nothing is held, so that other probes can use the group. No other
// source is asked.

const (
	stabilityRounds = 3
	stabilityGap    = 15 * time.Second // from the end of a round to the next
)

// ProbeStability measures target's exit in three rounds in the background;
// the rounds arrive one by one in Probe().Stability[target]. Not beside
// ProbeAll; StopProbe ends it.
func (s *Service) ProbeStability(target string) error {
	return s.startProbe(&probeRun{target: target, main: true, stability: true}, "")
}

// round is what one round found.
type round struct {
	facts   []model.SourceFact
	network string // where the direct exit was measured (directNetwork)
	err     error  // why there is no address
	void    bool   // nothing was asked, or not through the exit: no record of it
}

// runStability runs the rounds of r.
func (s *Service) runStability(r *probeRun) {
	gap := s.probeRoundGap
	if gap == 0 {
		gap = stabilityGap
	}
	var failure error // of the last round without an address
	valid := false
	for i := range stabilityRounds {
		if i > 0 && !waitContext(r.ctx, gap) {
			return
		}
		rd := s.stabilityRound(r)
		if r.ctx.Err() != nil {
			return // endProbe closes the report
		}
		sample := model.StabilitySample{At: s.d.now()}
		if rd.err != nil {
			failure = rd.err
		} else {
			f := rd.facts[len(rd.facts)-1] // the source that answered
			sample.OK, sample.IPs, sample.Millis = true, ipquality.Addresses(rd.facts), max(f.Millis, 1)
			valid = true
		}
		s.updateStability(r, func(rep *model.StabilityReport) { rep.Samples = append(rep.Samples, sample) })
		if !rd.void {
			s.recordRound(r, rd)
		}
	}
	s.updateStability(r, func(rep *model.StabilityReport) {
		if !valid {
			rep.Error = failure.Error()
		}
		rep.Running, rep.CheckedAt = false, s.d.now()
	})
}

// waitContext waits for d; false = ctx ended first.
func waitContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// stabilityRound is one round. It holds the probe group while it asks.
func (s *Service) stabilityRound(r *probeRun) round {
	ctx, cancel := context.WithTimeout(r.ctx, probeLockWait)
	locked := s.lockProbeExit(ctx)
	cancel()
	if !locked {
		return round{err: errProbeGroupBusy, void: true}
	}
	defer s.probeExitMu.Unlock()
	client, err := s.probeClient(r.ctx, r.target)
	if err != nil {
		return round{err: err, void: true}
	}
	defer client.CloseIdleConnections()
	rd := round{network: s.directNetwork(r), facts: s.askAddress(r, client)}
	s.settleSources(r)
	if err := s.directLost(r.target); err != nil {
		return round{err: err, void: true}
	}
	if s.directNetwork(r) != rd.network {
		rd.network = "" // it changed meanwhile
	}
	if len(ipquality.Addresses(rd.facts)) == 0 {
		rd.err = errNoAddress(rd.facts)
	}
	return rd
}

// askAddress asks Cloudflare, and ipify when that gives no address.
func (s *Service) askAddress(r *probeRun, client *http.Client) []model.SourceFact {
	trace, _ := s.ask(r, client, model.SourceCloudflare, s.traceURL(), echoTimeout)
	facts := []model.SourceFact{trace}
	if trace.Status != model.SourceOK && r.ctx.Err() == nil {
		facts = append(facts, s.askUnpaused(r, client, model.SourceIpify, ipifyURL, echoTimeout, false))
	}
	return facts
}

// updateStability is updateIP for the rounds.
func (s *Service) updateStability(r *probeRun, fn func(rep *model.StabilityReport)) {
	s.mu.Lock()
	rep, ok := s.state.probe.stable[r.target]
	ok = ok && s.state.probe.runs[r]
	if ok {
		fn(&rep)
		s.state.probe.stable[r.target] = rep
	}
	s.mu.Unlock()
	if ok {
		s.em.emit(TopicProbe)
	}
}

// stopStability closes the report of r that was ended before its last
// round, with why; call with mu held.
func (p *probeState) stopStability(r *probeRun, why string, now time.Time) {
	if rep, ok := p.stable[r.target]; ok && r.stability && rep.Running {
		rep.Error = why
		rep.Running, rep.CheckedAt = false, now
		p.stable[r.target] = rep
	}
}
