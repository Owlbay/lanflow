package app

import (
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/locate"
	"lanflow/internal/model"
)

// Publishing what a run found: every write goes through updateIP,
// updateServices or updateStability, which drop it once the run has ended.

// probeLive reports whether r has not ended.
func (s *Service) probeLive(r *probeRun) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.probe.runs[r]
}

// updateIP lets fn change r's 出口 IP report, with mu held, and announces
// it. After r has ended it does nothing.
func (s *Service) updateIP(r *probeRun, fn func(rep *model.IPReport)) {
	s.mu.Lock()
	rep, ok := s.state.probe.ip[r.target]
	ok = ok && s.state.probe.runs[r]
	if ok {
		fn(&rep)
		s.state.probe.ip[r.target] = rep
	}
	s.mu.Unlock()
	if ok {
		s.em.emit(TopicProbe)
	}
}

// updateServices is updateIP for a table of services.
func (s *Service) updateServices(r *probeRun, of serviceReports, fn func(rep *model.UnlockReport)) {
	s.mu.Lock()
	reports := of(&s.state.probe)
	rep, ok := reports[r.target]
	ok = ok && s.state.probe.runs[r]
	if ok {
		fn(&rep)
		reports[r.target] = rep
	}
	s.mu.Unlock()
	if ok {
		s.em.emit(TopicProbe)
	}
}

// addFact puts f in the place of what was known of its source, draws the
// conclusions anew and publishes both. So a run that is stopped keeps
// conclusions that match the answers it got.
func (s *Service) addFact(r *probeRun, f model.SourceFact) {
	r.work.Lock()
	defer r.work.Unlock()
	if i := slices.IndexFunc(r.facts, func(o model.SourceFact) bool { return o.Source == f.Source }); i >= 0 {
		r.facts[i] = f
	} else {
		// Only ipify comes later, and it belongs behind Cloudflare.
		r.facts = slices.Insert(r.facts, 1, f)
	}
	if r.evidence == nil {
		r.evidence = map[string]ipquality.Evidence{}
	}
	for _, ip := range ipquality.Addresses(r.facts) {
		if _, ok := r.evidence[ip]; !ok {
			r.evidence[ip] = s.localEvidence(ip)
		}
	}
	s.conclude(r)
}

// conclude draws the conclusions from what r knows and publishes them with
// the facts; call with r.work held.
func (s *Service) conclude(r *probeRun) {
	addrs := ipquality.Merge(r.facts, r.evidence)
	plan := ipquality.Plan{Registry: r.online && r.set.Registry}
	if len(addrs) > 0 {
		plan.Lists = s.plannedLists(addrs[0].IP)
	}
	valid, planned := ipquality.Completeness(plan, r.facts, addrs)
	s.updateIP(r, func(rep *model.IPReport) {
		rep.Sources = slices.Clone(r.facts)
		rep.Addresses = addrs
		rep.Valid, rep.Planned = valid, planned
		if len(addrs) == 0 {
			return
		}
		seen := make([]string, len(addrs))
		for i, a := range addrs {
			seen[i] = a.IP
		}
		p := &s.state.probe
		if p.addrs == nil {
			p.addrs = map[string][]string{}
		}
		p.addrs[r.target] = seen
		if p.planned == nil {
			p.planned = map[string][]string{}
		}
		p.planned[r.target] = plan.Lists
	})
}

// addresses are the addresses the sources of r saw so far, the primary one
// first.
func (r *probeRun) addresses() []string {
	r.work.Lock()
	defer r.work.Unlock()
	return ipquality.Addresses(r.facts)
}

// localEvidence is what the local databases and the network lists say about
// ip. It must not come from an exit info, whose places are filled in from the
// trace.
func (s *Service) localEvidence(ip string) ipquality.Evidence {
	info := s.d.loc.Lookup(ip)
	ev := ipquality.Evidence{Info: info, ASNKind: locate.Kind(info.ASN, info.ISP)}
	ev.Lists, ev.ListsChecked = s.matchLists(ip, info.ASN)
	return ev
}

// finishIP closes the 出口 IP report.
func (s *Service) finishIP(r *probeRun) {
	s.updateIP(r, func(rep *model.IPReport) {
		if len(rep.Addresses) == 0 {
			for i := range rep.Sources {
				if rep.Sources[i].Status == model.SourcePending {
					rep.Sources[i].Status = model.SourceSkipped // no address to ask about
				}
			}
			rep.Error = errNoAddress(rep.Sources).Error()
			rep.LastKnown, rep.LastKnownAt = r.last, r.lastAt
		}
		rep.Running, rep.CheckedAt = false, s.d.now()
	})
}

// reportDead says of r, which asked the sources and the services, that not
// one of them answered in any way.
func (s *Service) reportDead(r *probeRun) {
	s.updateIP(r, func(rep *model.IPReport) {
		rep.Error = i18n.Tf("经该出口的请求全部失败：%s", failures(rep.Sources))
	})
	dead := func(rep *model.UnlockReport) { rep.Error = i18n.T("经该出口的请求全部失败") }
	s.updateServices(r, unlockReports, dead)
	if r.reach {
		s.updateServices(r, reachReports, dead)
	}
}

// failProbe publishes that r has no result because of err: nothing could
// be asked. After r has ended it does nothing, like every other write: err
// may be no more than its cancellation.
func (s *Service) failProbe(r *probeRun, err error) { s.writeFailure(r, err, false) }

// retractProbe is failProbe for results that cannot be trusted. It takes
// back also what a run that was stopped has kept, unless a newer run writes
// there now. (One that has finished there cannot have found anything: r
// holds probeExitMu.)
func (s *Service) retractProbe(r *probeRun, err error) { s.writeFailure(r, err, true) }

func (s *Service) writeFailure(r *probeRun, err error, ended bool) {
	s.mu.Lock()
	p := &s.state.probe
	live, now := p.runs[r], s.d.now()
	if !live && !ended {
		s.mu.Unlock()
		return
	}
	if r.ip && ended {
		delete(p.addrs, r.target)
	}
	if rep, ok := p.ip[r.target]; ok && r.ip && (live || !rep.Running) {
		out := model.IPReport{Target: r.target, Round: r.round, Error: err.Error(), LastKnown: r.last, LastKnownAt: r.lastAt, GeoAt: rep.GeoAt, ASNAt: rep.ASNAt, CheckedAt: now}
		for _, f := range rep.Sources {
			status := model.SourceSkipped
			if f.Status == model.SourceOff {
				status = model.SourceOff
			}
			out.Sources = append(out.Sources, model.SourceFact{Source: f.Source, Status: status, RecentOK: f.RecentOK, RecentTotal: f.RecentTotal})
		}
		p.ip[r.target] = out
	}
	for _, reports := range p.services(r) {
		rep, ok := reports[r.target]
		if !ok || !live && rep.Running {
			continue
		}
		out := model.UnlockReport{Target: r.target, Round: r.round, Error: err.Error(), CheckedAt: now}
		for _, res := range rep.Results {
			out.Results = append(out.Results, model.UnlockResult{Service: res.Service, Status: model.UnlockPending})
		}
		failPending(out.Results, i18n.Tf("未检测：%v", err))
		reports[r.target] = out
	}
	s.mu.Unlock()
	s.em.emit(TopicProbe)
}

// failPending gives the checks that have no result yet note as the reason.
func failPending(results []model.UnlockResult, note string) {
	for i := range results {
		if results[i].Status == model.UnlockPending {
			results[i].Status, results[i].Note = model.UnlockError, note
		}
	}
}

// failures names the sources that were asked and gave nothing, with why.
func failures(facts []model.SourceFact) string {
	var out []string
	for _, f := range facts {
		if why := failureText(f); why != "" {
			out = append(out, f.Source+": "+why)
		}
	}
	return strings.Join(out, "; ")
}

func failureText(f model.SourceFact) string {
	switch f.Status {
	case model.SourceTimeout:
		return i18n.T("超时")
	case model.SourceLimited:
		return i18n.T("限流")
	case model.SourceRefused:
		return i18n.T("拒绝访问")
	case model.SourceInvalid:
		return i18n.T("返回的内容无效")
	case model.SourcePaused:
		// Not why: once limited is enough, as is failing several times.
		return i18n.T("暂停中") + i18n.Tf("（%s 后再试）", f.RetryAt.Format("15:04"))
	case model.SourceFailed:
		if f.Detail != "" {
			return f.Detail
		}
		return i18n.T("连接失败")
	}
	return ""
}
