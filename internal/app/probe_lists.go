package app

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/iplist"
	"lanflow/internal/ipquality"
	"lanflow/internal/locate"
	"lanflow/internal/model"
)

// The published network lists of the 检测 page (package iplist): clouds, CDN
// and Tor, iCloud Private Relay, Spamhaus DROP. Each group is on unless the
// user turns it off in 检测设置. A list that was never obtained is downloaded
// when a check starts (ProbeAll, an online ProbeIP), never before; later
// ProbeAll refreshes the lists that are due, but for those that failed a
// while ago (iplist.Store.Due), and UpdateProbeLists any on request. Turning
// a group off deletes its files, and turning it on again downloads it at once.
//
// A download is no part of a run: it does not use the probe group, holds up
// nothing, and goes on when the run is stopped. When a list has changed, the
// results on this machine are compared again (relist).
//
// Whether a list may be used or asked for is read from the settings each
// time, and a download is registered under the same lock (updateLists), so
// that none can start after its group was turned off.

const (
	// listTimeout is for one file through one client, the body included: at
	// 40 KB/s it is enough for Apple's 12 MB. A server that does not answer
	// is given up much earlier (netx), as is one that stops sending (iplist).
	listTimeout = 5 * time.Minute
	// listParallel is how many lists are downloaded at once.
	listParallel = 3
	// listInfoTTL bounds how often ProbeLists looks at the store: a list can
	// expire without any event.
	listInfoTTL = 5 * time.Second
)

var errNoLists = i18n.Error("没有已启用的名单可以更新。")

// listState is the lists' part of probeState.
type listState struct {
	updates map[string]*listUpdate // by list: asked for and not over yet
	slots   chan struct{}          // one taken by each download, listParallel at most

	info   []model.ProbeList // what ProbeLists read last, nil = read again
	infoAt time.Time
	gen    int // counts the changes: what was read before one is not kept
}

// listUpdate is a list waiting for its download or being downloaded.
type listUpdate struct {
	id     string
	ctx    context.Context
	cancel context.CancelFunc
}

// ProbeListIDs are the network lists (model.ProbeList.ID) set turns on.
func ProbeListIDs(set model.ProbeSettings) []string {
	var groups []string
	for group, on := range map[string]bool{
		iplist.GroupNetwork: set.NetworkLists,
		iplist.GroupRelay:   set.AppleRelay,
		iplist.GroupDROP:    set.SpamhausDROP,
	} {
		if on {
			groups = append(groups, group)
		}
	}
	return iplist.IDs(groups...)
}

// enabledLists are the lists turned on now.
func (s *Service) enabledLists() []string {
	s.mu.Lock()
	set := s.state.settings.Probe
	s.mu.Unlock()
	return ProbeListIDs(set)
}

// ProbeLists returns the state of every network list. A list is Updating
// also when its download has ended since the call began: the files may have
// been read before that, and their state must not pass for what the download
// brought. The change that follows (TopicProbe) shows it.
func (s *Service) ProbeLists() []model.ProbeList {
	now := s.d.now()
	s.mu.Lock()
	l := s.state.probe.lists
	was := maps.Clone(l.updates)
	s.mu.Unlock()
	if age := now.Sub(l.infoAt); l.info == nil || age < 0 || age >= listInfoTTL {
		l.info = s.lists.Status()
		s.mu.Lock()
		if to := &s.state.probe.lists; to.gen == l.gen {
			to.info, to.infoAt = l.info, now
		}
		s.mu.Unlock()
	}
	out := slices.Clone(l.info)
	s.mu.Lock()
	defer s.mu.Unlock()
	on := ProbeListIDs(s.state.settings.Probe)
	for i := range out {
		out[i].Enabled = slices.Contains(on, out[i].ID)
		out[i].Updating = was[out[i].ID] != nil || s.state.probe.lists.updates[out[i].ID] != nil
	}
	return out
}

// listsChanged makes ProbeLists look again.
func (s *Service) listsChanged() {
	s.mu.Lock()
	s.state.probe.lists.outdated()
	s.mu.Unlock()
	s.em.emit(TopicProbe)
}

// outdated drops what was read of the lists. The caller holds Service.mu.
func (l *listState) outdated() {
	l.gen++
	l.info = nil
}

// ---- downloading and deleting ----

// UpdateProbeLists downloads the lists named in ids, or all, in the
// background, due or not; those turned off are left out.
func (s *Service) UpdateProbeLists(ids []string) error {
	on := s.enabledLists()
	if len(ids) > 0 {
		on = slices.DeleteFunc(on, func(id string) bool { return !slices.Contains(ids, id) })
	}
	if len(on) == 0 {
		return errNoLists
	}
	s.updateLists(on)
	return nil
}

// refreshLists downloads those of the enabled lists that pick chooses, in the
// background.
func (s *Service) refreshLists(pick func(ids []string) []string) {
	on := s.enabledLists()
	if len(on) == 0 {
		return
	}
	s.goBackground(func() {
		if ids := pick(on); len(ids) > 0 {
			s.updateLists(ids)
		}
	})
}

// updateLists downloads ids in the background, except those that are off or on
// their way already: some side by side, and Apple's big one when the others
// are done.
func (s *Service) updateLists(ids []string) {
	var ups []*listUpdate
	s.mu.Lock()
	on, l := ProbeListIDs(s.state.settings.Probe), &s.state.probe.lists
	if l.updates == nil {
		l.updates = map[string]*listUpdate{}
		l.slots = make(chan struct{}, listParallel)
	}
	slots := l.slots
	for _, id := range ids {
		if !slices.Contains(on, id) || l.updates[id] != nil {
			continue
		}
		u := &listUpdate{id: id}
		u.ctx, u.cancel = context.WithCancel(s.rootCtx)
		l.updates[id] = u
		ups = append(ups, u)
	}
	s.mu.Unlock()
	if len(ups) == 0 {
		return
	}
	s.em.emit(TopicProbe)
	s.goBackground(func() {
		var small sync.WaitGroup
		defer small.Wait()
		for _, u := range ups {
			if u.id == iplist.Apple {
				small.Wait() // it is the last of ups
			}
			slots <- struct{}{}
			small.Go(func() {
				defer func() { <-slots }()
				defer s.elog.CatchPanic("background")
				s.updateList(u)
			})
		}
	})
}

// updateList runs u and compares the results again. That goes for a failed
// update too: of a list of several files some may have been updated, and they
// are in use already.
func (s *Service) updateList(u *listUpdate) {
	defer u.cancel()
	// The running core's proxy first, then directly, as for the downloads
	// from GitHub.
	status := s.lists.Update(u.ctx, s.githubClients(listTimeout), []string{u.id})[u.id]
	if status != model.SourceCanceled { // else whoever stopped it compares again
		if status != model.SourceOK {
			s.alog.Warnf("network list %s not updated: %s", u.id, status)
		}
		s.relist()
	}
	s.mu.Lock()
	l := &s.state.probe.lists
	if l.updates[u.id] == u {
		delete(l.updates, u.id)
	}
	l.outdated() // with the end, or the old state would show as the new one
	s.mu.Unlock()
	s.em.emit(TopicProbe)
}

// dropLists stops the downloads of ids and deletes the lists, in memory and
// on disk.
func (s *Service) dropLists(ids []string) error {
	s.mu.Lock()
	for _, id := range ids {
		if u := s.state.probe.lists.updates[id]; u != nil {
			u.cancel()
			delete(s.state.probe.lists.updates, id)
		}
	}
	s.mu.Unlock()
	err := s.lists.Remove(ids)
	s.listsChanged()
	return err
}

// followLists brings the lists in line with the settings, which were old
// before: what was turned on is downloaded, what was turned off deleted. The
// caller holds opMu, so that two changes are followed in their order.
func (s *Service) followLists(old model.ProbeSettings) {
	was, on := ProbeListIDs(old), s.enabledLists()
	without := func(ids, others []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(others, id) })
	}
	if off := without(was, on); len(off) > 0 {
		if err := s.dropLists(off); err != nil {
			s.alog.Warnf("network lists not deleted: %v", err)
		}
		s.goBackground(s.relist)
	}
	s.updateLists(without(on, was))
}

// ---- comparing ----

// matchLists compares ip, and asn with Spamhaus ASN-DROP, with the enabled
// lists.
func (s *Service) matchLists(ip, asn string) (hits []model.ListHit, checked []string) {
	ids := s.enabledLists()
	addr, err := netip.ParseAddr(ip)
	if len(ids) == 0 || err != nil {
		return nil, nil
	}
	hits, checked = s.lists.Lookup(addr, ids)
	if !slices.Contains(ids, iplist.DROP) {
		return hits, checked
	}
	// The addresses and the networks are one list to the user: it is only
	// clear of the exit when both were compared, which without an ASN the
	// networks were not.
	hit, compared := s.lists.LookupASN(asn)
	if hit != nil {
		hits = append(hits, *hit)
	}
	listed := slices.ContainsFunc(hits, func(h model.ListHit) bool { return h.List == iplist.DROP })
	switch at := slices.Index(checked, iplist.DROP); {
	case listed && at < 0:
		checked = append(checked, iplist.DROP)
	case !listed && !compared && at >= 0:
		checked = slices.Delete(checked, at, at+1)
	}
	return hits, checked
}

// plannedLists are the enabled lists ip should be compared with
// (ipquality.Plan).
func (s *Service) plannedLists(ip string) []string {
	ids := s.enabledLists()
	addr, err := netip.ParseAddr(ip)
	if len(ids) == 0 || err != nil {
		return nil
	}
	return s.lists.Covering(addr, ids)
}

// listMatch is what the lists say about an address.
type listMatch struct {
	hits             []model.ListHit
	checked, planned []string
}

// relist compares every result on this machine with the lists as they are
// now and draws the conclusions anew. Call it after a list has changed.
func (s *Service) relist() {
	s.listWork.Lock() // the last of several calls sees the final state
	defer s.listWork.Unlock()

	// First what the live runs go on concluding from.
	s.mu.Lock()
	live := slices.Collect(maps.Keys(s.state.probe.runs))
	s.mu.Unlock()
	for _, r := range live {
		s.relistRun(r)
	}

	// Then the reports. One published from here on has the new lists.
	asns := map[string]string{} // by address
	s.mu.Lock()
	for _, rep := range s.state.probe.ip {
		for _, a := range rep.Addresses {
			asns[a.IP] = a.Local.ASN
		}
		if a := rep.LastKnown; a != nil {
			asns[a.IP] = a.Local.ASN
		}
	}
	s.mu.Unlock()
	if len(asns) == 0 {
		return
	}
	found := map[string]listMatch{}
	for ip, asn := range asns {
		var m listMatch
		m.hits, m.checked = s.matchLists(ip, asn)
		m.planned = s.plannedLists(ip)
		found[ip] = m
	}
	s.mu.Lock()
	for target, rep := range s.state.probe.ip {
		if relistReport(&rep, found) {
			s.state.probe.ip[target] = rep
			if len(rep.Addresses) > 0 {
				s.state.probe.planned[target] = found[rep.Addresses[0].IP].planned
			}
		}
	}
	s.mu.Unlock()
	s.em.emit(TopicProbe)
}

// relistRun is relist for what r has collected.
func (s *Service) relistRun(r *probeRun) {
	r.work.Lock()
	defer r.work.Unlock()
	for ip, ev := range r.evidence {
		ev.Lists, ev.ListsChecked = s.matchLists(ip, ev.Info.ASN)
		r.evidence[ip] = ev
	}
	s.mu.Lock()
	last := r.last
	s.mu.Unlock()
	if last == nil {
		return
	}
	var m listMatch
	m.hits, m.checked = s.matchLists(last.IP, last.Local.ASN)
	last = relistLast(last, m)
	s.mu.Lock()
	r.last = last
	s.mu.Unlock()
}

// relistReport draws rep's conclusions anew with found, by address, and
// reports whether it changed. A report with an address that is not in found
// was published after the lists had changed and stays as it is.
func relistReport(rep *model.IPReport, found map[string]listMatch) bool {
	if rep.LastKnown != nil {
		m, ok := found[rep.LastKnown.IP]
		if ok {
			rep.LastKnown = relistLast(rep.LastKnown, m)
		}
		return ok
	}
	if len(rep.Addresses) == 0 {
		return false
	}
	evidence := map[string]ipquality.Evidence{}
	for _, a := range rep.Addresses {
		m, ok := found[a.IP]
		if !ok {
			return false
		}
		evidence[a.IP] = evidenceOf(a, m)
	}
	registry := slices.ContainsFunc(rep.Sources, func(f model.SourceFact) bool {
		return f.Source == model.SourceRegistry && f.Status != model.SourceOff
	})
	rep.Addresses = ipquality.Merge(rep.Sources, evidence)
	rep.Valid, rep.Planned = ipquality.Completeness(
		ipquality.Plan{Lists: found[rep.Addresses[0].IP].planned, Registry: registry}, rep.Sources, rep.Addresses)
	return true
}

// relistLast is a, an address known from before a run, with m.
func relistLast(a *model.ExitAddress, m listMatch) *model.ExitAddress {
	return new(ipquality.LocalOnly(a.IP, evidenceOf(*a, m)))
}

// evidenceOf is the evidence a was concluded from, with m for the lists.
func evidenceOf(a model.ExitAddress, m listMatch) ipquality.Evidence {
	return ipquality.Evidence{
		Info: a.Local, ASNKind: locate.Kind(a.Local.ASN, a.Local.ISP), Registry: a.Registry,
		Lists: m.hits, ListsChecked: m.checked,
	}
}
