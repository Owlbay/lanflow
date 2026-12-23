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

const srcGeoDB = "GeoLite2-ASN / GeoIP" // IPReport.SourceNames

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
		fillPrimary(rep)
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

// finishIP closes the 出口 IP report and reports whether it has an address.
func (s *Service) finishIP(r *probeRun) (found bool) {
	s.updateIP(r, func(rep *model.IPReport) {
		if found = len(rep.Addresses) > 0; !found {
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
	return found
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
		out := model.IPReport{Target: r.target, Error: err.Error(), LastKnown: r.last, LastKnownAt: r.lastAt, GeoAt: rep.GeoAt, ASNAt: rep.ASNAt, CheckedAt: now}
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
		out := model.UnlockReport{Target: r.target, Error: err.Error(), CheckedAt: now}
		for _, res := range rep.Results {
			out.Results = append(out.Results, model.UnlockResult{Service: res.Service, Status: model.UnlockPending})
		}
		failPending(out.Results, i18n.T("出口不可用"))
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
		return i18n.T("多次失败，暂停中")
	case model.SourceFailed:
		if f.Detail != "" {
			return f.Detail
		}
		return i18n.T("连接失败")
	}
	return ""
}

// fillPrimary writes the single-address fields of rep, which the page reads
// until it shows Addresses, from the primary address and the sources that
// saw it.
func fillPrimary(rep *model.IPReport) {
	rep.SourceNames, rep.Risk = nil, nil
	var risk []model.SourceFact
	for _, f := range rep.Sources {
		if f.Status == model.SourceOK && f.IP != "" {
			rep.SourceNames = append(rep.SourceNames, f.Source)
		}
		if f.Source == model.SourceIPQuery || f.Source == model.SourceIPPure {
			risk = append(risk, f)
		}
	}
	rep.RiskError = failures(risk)
	if len(rep.Addresses) == 0 {
		return
	}
	a := rep.Addresses[0]
	rep.IP, rep.Place, rep.Kind = a.IP, a.Place, a.Kind
	rep.ASN, rep.Org = a.Local.ASN, a.Local.ISP
	if a.Local.Place != nil {
		rep.DBCountry = a.Local.Place.Country
	}
	if rep.ASN != "" || rep.Org != "" || rep.DBCountry != "" {
		rep.SourceNames = append(rep.SourceNames, srcGeoDB)
	}
	for _, f := range rep.Sources {
		if f.Status != model.SourceOK || f.IP != a.IP {
			continue
		}
		if f.Source == model.SourceCloudflare {
			rep.Colo = f.Colo
		}
		if f.Broadcast != nil {
			rep.Native = model.NativeYes
			if *f.Broadcast {
				rep.Native = model.NativeBroadcast
			}
			rep.NativeWhy = i18n.Tf("%s 判定", f.Source)
		}
	}
	for _, f := range risk {
		if f.Status == model.SourceOK && f.IP == a.IP {
			rep.Risk = append(rep.Risk, riskInfo(f))
		}
	}
}

// riskInfo is f as a RiskInfo. That one has no "not reported": a group of
// fields is marked present only when the source gave every field that is
// shown with it, else a missing one would read as "no".
func riskInfo(f model.SourceFact) model.RiskInfo {
	is := func(b *bool) bool { return b != nil && *b }
	out := model.RiskInfo{Source: f.Source, RegionOfBlock: f.Country}
	if f.Proxy != nil && f.VPN != nil && f.Datacenter != nil && f.Mobile != nil {
		out.HasFlags, out.Proxy, out.Hosting, out.Mobile = true, is(f.Proxy) || is(f.VPN), is(f.Datacenter), is(f.Mobile)
	}
	if f.Score != nil && f.Residential != nil {
		out.HasScore, out.Score, out.Residential = true, *f.Score, is(f.Residential)
	}
	out.HasBroadcast, out.Broadcast = f.Broadcast != nil, is(f.Broadcast)
	return out
}
