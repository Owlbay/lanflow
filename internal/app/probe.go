package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

// 检测 page (docs/design.md §5.7): what an exit looks like from the
// outside, measured by Lanflow itself and only when the user asks.
//
// One press is one run (probeRun): this machine's leaks (leak.go), the
// 出口 IP (probe_sources.go asks, package ipquality concludes, and
// probe_depth.go looks further into the address), the services of unlock.go
// and, when turned on, those of reach.go. ProbeIP, ProbeUnlock and
// ProbeReach are runs of one part. ProbeStability (probe_stability.go) is a
// run of its own that measures the exit three times.
// Results land in state.probe as they come (probe_publish.go), announced
// by TopicProbe.
//
// Every request about the exit takes one path, chosen once per run: a node
// is selected in the hidden LANFLOW-PROBE group and reached through the
// core's probe listener; the direct exit has a client of its own
// (deps.directProbe). When the path cannot be had the run says so; it never
// takes another. The run holds probeExitMu from choosing the node until its
// last request is over, so that nothing switches the group under it
// (ProbeStability: for each round).
//
// A run ends early when the user stops it and when something happens that
// may move the exit (endProbeRuns) or takes its node away
// (endLostProbeRuns); what it leaves unfinished then says which it was.
// Ending only voids and cancels it, and waits for nothing: whatever still
// arrives is dropped, since every write first checks that its run is live.
//
// Locks: mu guards the state, the set of live runs and the fields marked
// so, and is never held across a request, a database lookup or an emit (a
// listener reads the API back). A run's own work lock is taken before mu.

const (
	probeLockWait      = 20 * time.Second // for another probe to leave the probe group
	probeUnlockTimeout = 30 * time.Second // each table of services, once the exit is ours: two turns of unlockTimeout
	probeDepthTimeout  = 30 * time.Second // all of probe_depth.go, beside the services
	probeClientTimeout = 10 * time.Second // the longest single request of a run, but for the services (unlockTimeout)
	directNetTimeout   = 5 * time.Second  // to learn which network this machine is in
)

var (
	errProbeBusy    = i18n.Error("这个出口正在检测中，请稍候。")
	errProbeRunning = i18n.Error("已有一轮检测正在进行，请等它完成或先停止。")
	errProbePort    = i18n.Error("探测端口不可用")
	errProbeNoNode  = i18n.Error("请选择要检测的出口。")
)

// ending is what ended a run (endProbe).
type ending int

const (
	endedByUser    ending = iota
	endedByChange         // of the network or the settings, when the caller does not say more
	endedByNetwork        // the network changed, or the machine woke up
	endedByReload         // the core was restarted or read its config again
	endedByStop           // the core stopped
	endedByLoss           // the core no longer has the node
	endedByCut            // the user closed all connections, the run's among them
)

func (e ending) text() string {
	switch e {
	case endedByChange:
		return i18n.T("网络或设置已变化，请重新检测")
	case endedByNetwork:
		return i18n.T("网络已变化，请重新检测")
	case endedByReload:
		return i18n.T("内核已重启或重新加载，请重新检测")
	case endedByStop:
		return i18n.T("内核已停止，请重新检测")
	case endedByCut:
		return i18n.T("所有连接已被关闭，请重新检测")
	case endedByLoss:
		return i18n.T("节点已不存在，请重新选择出口")
	}
	return i18n.T("已停止")
}

// probeState is the 检测 page's part of Service.state (guarded by mu).
type probeState struct {
	ip     map[string]model.IPReport
	unlock map[string]model.UnlockReport
	reach  map[string]model.UnlockReport // 更多服务
	stable map[string]model.StabilityReport
	runs   map[*probeRun]bool // the live ones
	round  uint64             // of the run started last (probeRun.round)
	main   *probeRun          // the live ProbeAll or ProbeStability, nil = none
	// addrs are the addresses each exit was last seen from, the primary one
	// first. Unlike the reports they stay while an exit is checked again. The
	// direct one goes when the network changes (forgetDirect).
	addrs map[string][]string
	// planned are the lists the primary address of each report is to be
	// compared with (plannedLists).
	planned map[string][]string
	lists   listState // probe_lists.go
}

// probeRun is one run. Its identity is its number: a run missing from
// probeState.runs has ended and may publish nothing any more.
type probeRun struct {
	target                  string
	round                   uint64 // model.IPReport.Round, set as it starts
	main                    bool   // ProbeAll or ProbeStability: one at a time
	leak, ip, unlock, reach bool   // the parts it runs
	stability               bool   // it is a ProbeStability and has no parts
	online                  bool   // the 出口 IP part also asks the third parties
	set                     model.ProbeSettings
	history                 historyMark // probe_history.go

	ctx    context.Context
	cancel context.CancelFunc

	// Guarded by Service.mu.
	leakGen uint64             // the leak check it started, 0 = none
	last    *model.ExitAddress // the exit's address as last measured, before this run
	lastAt  time.Time

	retried atomic.Bool // the retry the risk sources share is spent

	// work serialises adding what a source said and concluding from it.
	work     sync.Mutex
	facts    []model.SourceFact // in display order
	evidence map[string]ipquality.Evidence
	attempts []ipquality.Attempt // every request made
}

// Probe returns the state of every probe (copied).
func (s *Service) Probe() model.ProbeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.state.probe
	out := model.ProbeState{
		IP: make(map[string]model.IPReport, len(p.ip)), Unlock: copyServices(p.unlock), Reach: copyServices(p.reach),
		Stability: make(map[string]model.StabilityReport, len(p.stable)),
	}
	for k, v := range p.ip {
		// What the elements point to is never changed once published.
		v.Addresses = append([]model.ExitAddress(nil), v.Addresses...)
		v.Sources = append([]model.SourceFact(nil), v.Sources...)
		p.compare(&v)
		v.ListsPending = p.pendingLists(v)
		out.IP[k] = v
	}
	for k, v := range p.stable {
		v.Samples = slices.Clone(v.Samples)
		for i := range v.Samples {
			v.Samples[i].IPs = slices.Clone(v.Samples[i].IPs)
		}
		out.Stability[k] = v
	}
	if p.main != nil {
		out.Run = model.ProbeRun{Target: p.main.target, Running: true}
	}
	return out
}

// pendingLists are the lists that rep's primary address has not been compared
// with and that are being downloaded: it will be when they arrive.
func (p *probeState) pendingLists(rep model.IPReport) (out []string) {
	if len(rep.Addresses) == 0 {
		return nil
	}
	for _, id := range p.planned[rep.Target] {
		if p.lists.updates[id] != nil && !slices.Contains(rep.Addresses[0].ListsChecked, id) {
			out = append(out, id)
		}
	}
	return out
}

func copyServices(in map[string]model.UnlockReport) map[string]model.UnlockReport {
	out := make(map[string]model.UnlockReport, len(in))
	for k, v := range in {
		v.Results = append([]model.UnlockResult(nil), v.Results...)
		out[k] = v
	}
	return out
}

// compare says how rep's primary address relates to the other exits checked
// since the program started, and to the direct one if that was checked in
// this network. It is worked out on every read: checking one exit changes
// what is true of the others.
func (p *probeState) compare(rep *model.IPReport) {
	if len(rep.Addresses) == 0 {
		return
	}
	ip := rep.Addresses[0].IP
	for exit, addrs := range p.addrs {
		if exit != rep.Target && exit != model.ProbeDirect && addrs[0] == ip {
			rep.SameExit = append(rep.SameExit, exit)
		}
	}
	slices.Sort(rep.SameExit)
	if rep.Target != model.ProbeDirect {
		rep.DirectSame = sameAsDirect(p.addrs[model.ProbeDirect], ip)
	}
}

// sameAsDirect says whether ip is among the addresses the direct connection
// was seen from; nil when none of those is of ip's family, since the one to
// compare with was not obtained then.
func sameAsDirect(direct []string, ip string) *bool {
	if slices.Contains(direct, ip) {
		return new(true)
	}
	v6 := strings.Contains(ip, ":")
	if slices.ContainsFunc(direct, func(d string) bool { return strings.Contains(d, ":") == v6 }) {
		return new(false)
	}
	return nil
}

// probeNodesLocked is the snapshot with the nodes that only the proxy
// providers have. complete reports that these could be read: otherwise a node
// missing here may exist all the same. Call with mu held.
func (s *Service) probeNodesLocked() (snap model.ProxySnapshot, complete bool) {
	return s.state.proxies.WithProviderNodes(s.state.pprovs), s.state.pprovsOK
}

// checkTarget validates a probe target against the running core.
func (s *Service) checkTarget(target string) error {
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	snap, complete := s.probeNodesLocked()
	s.mu.Unlock()
	if target == "" {
		return errProbeNoNode
	}
	if target == model.ProbeDirect {
		return nil
	}
	if !running {
		return errCoreNotRunning
	}
	// While the nodes are not all known, the core says whether it has this one.
	if p, ok := snap.Proxies[target]; !ok && complete || model.BuiltinProxy(target) {
		return fmt.Errorf(i18n.T("找不到节点「%s」"), target)
	} else if _, isGroup := groupTypes[p.Type]; isGroup {
		return fmt.Errorf(i18n.T("「%s」是代理组，请选择具体节点"), target)
	}
	return nil
}

// ---- starting and ending ----

// ProbeAll runs the three groups of the 检测 page in the background: the
// leak check (when the core runs and none is going), the 出口 IP of target
// and the services through it, 更多服务 only when the settings say so. One at
// a time. Network lists that are due are refreshed meanwhile.
func (s *Service) ProbeAll(target, leakDomain string) error {
	err := s.startProbe(&probeRun{target: target, main: true, leak: true, ip: true, unlock: true, online: true}, leakDomain)
	if err == nil {
		s.refreshLists(s.lists.Due)
	}
	return err
}

// ProbeIP measures target's exit in the background: Cloudflare and the
// local databases; with online the same as ProbeAll's 出口 IP, and the network
// lists that were never obtained are downloaded meanwhile. Progress and the
// result land in Probe().IP.
func (s *Service) ProbeIP(target string, online bool) error {
	err := s.startProbe(&probeRun{target: target, ip: true, online: online}, "")
	if err == nil && online {
		s.refreshLists(s.lists.Missing)
	}
	return err
}

// ProbeUnlock runs the unlock table through target in the background;
// results arrive one by one in Probe().Unlock[target].
func (s *Service) ProbeUnlock(target string) error {
	return s.startProbe(&probeRun{target: target, unlock: true}, "")
}

// ProbeReach runs the table of 更多服务 through target in the background,
// whether ProbeAll includes it or not; results arrive one by one in
// Probe().Reach[target].
func (s *Service) ProbeReach(target string) error {
	return s.startProbe(&probeRun{target: target, reach: true}, "")
}

func (s *Service) startProbe(r *probeRun, leakDomain string) error {
	if err := s.checkTarget(r.target); err != nil {
		return err
	}
	if r.recorded() {
		r.history = s.beginHistory()
	}
	r.ctx, r.cancel = context.WithCancel(s.rootCtx)
	s.mu.Lock()
	r.set = s.state.settings.Probe
	if r.main && !r.stability {
		r.reach = r.set.MoreServices
	}
	if err := s.probeBusyLocked(r); err != nil { // needs all parts of r
		s.mu.Unlock()
		r.cancel()
		return err
	}
	r.leak = r.leak && s.state.st.Core == model.CoreRunning && !s.state.leak.Checking
	p := &s.state.probe
	if p.runs == nil {
		p.runs = map[*probeRun]bool{}
	}
	p.runs[r] = true
	p.round++
	r.round = p.round
	if r.main {
		p.main = r
	}
	if r.ip {
		if p.ip == nil {
			p.ip = map[string]model.IPReport{}
		}
		r.facts = s.firstFacts(r)
		p.ip[r.target] = model.IPReport{Target: r.target, Round: r.round, Running: true, Sources: append([]model.SourceFact(nil), r.facts...)}
	}
	if r.unlock {
		if p.unlock == nil {
			p.unlock = map[string]model.UnlockReport{}
		}
		p.unlock[r.target] = pendingServices(r, unlockChecks)
	}
	if r.reach {
		if p.reach == nil {
			p.reach = map[string]model.UnlockReport{}
		}
		p.reach[r.target] = pendingServices(r, reachChecks)
	}
	if r.stability {
		if p.stable == nil {
			p.stable = map[string]model.StabilityReport{}
		}
		p.stable[r.target] = model.StabilityReport{Target: r.target, Running: true}
	}
	s.mu.Unlock()
	s.em.emit(TopicProbe)
	s.goBackground(func() { s.runProbe(r, leakDomain) })
	return nil
}

// pendingServices is r's report of checks as they start.
func pendingServices(r *probeRun, checks []unlockCheck) model.UnlockReport {
	rep := model.UnlockReport{Target: r.target, Round: r.round, Running: true, Results: make([]model.UnlockResult, len(checks))}
	for i, ck := range checks {
		rep.Results[i] = model.UnlockResult{Service: ck.Name, Status: model.UnlockPending}
	}
	return rep
}

// probeBusyLocked refuses a ProbeAll or ProbeStability beside another, and a
// run of a part of an exit that a live run covers; call with mu held.
func (s *Service) probeBusyLocked(r *probeRun) error {
	if r.main && s.state.probe.main != nil {
		return errProbeRunning
	}
	for o := range s.state.probe.runs {
		if o.target == r.target && (o.ip && r.ip || o.unlock && r.unlock || o.reach && r.reach) {
			return errProbeBusy
		}
	}
	return nil
}

// StopProbe ends the current ProbeAll or ProbeStability. What it has found
// stays.
func (s *Service) StopProbe() error {
	s.mu.Lock()
	r := s.state.probe.main
	s.mu.Unlock()
	if r != nil {
		s.endProbe(r, endedByUser)
	}
	return nil
}

// endProbeRuns ends every run: the core or the network is changing, so what
// would still arrive may be about another exit. It neither waits nor needs
// opMu; call it without mu.
func (s *Service) endProbeRuns() {
	s.endProbeRunsIf(endedByChange, func(*probeRun) bool { return true })
}

// endProbeRunsFor is endProbeRuns when the network changed or the core was
// stopped or loaded anew, which why says. The leak check
// goes too, whoever started it, and its last result is out of date. After
// other changes that follows from the settings (leakBasis).
func (s *Service) endProbeRunsFor(why ending) {
	s.staleLeak(why.text())
	s.endProbeRunsIf(why, func(*probeRun) bool { return true })
}

// endLostProbeRuns ends the runs whose node the core no longer has: the
// probe group refuses their requests from then on, which says nothing about
// the sources. Call it without mu, once both the proxies and their providers
// were read again.
func (s *Service) endLostProbeRuns() {
	s.endProbeRunsIf(endedByLoss, func(r *probeRun) bool {
		snap, complete := s.probeNodesLocked()
		_, ok := snap.Proxies[r.target]
		return complete && !ok && r.target != model.ProbeDirect
	})
}

// endProbeRunsIf ends the runs that cond, called with mu held, picks.
func (s *Service) endProbeRunsIf(why ending, cond func(r *probeRun) bool) {
	s.mu.Lock()
	var runs []*probeRun
	for r := range s.state.probe.runs {
		if cond(r) {
			runs = append(runs, r)
		}
	}
	s.mu.Unlock()
	for _, r := range runs {
		s.endProbe(r, why)
	}
}

// forgetDirect drops the direct exit's address, which was another network's,
// and marks what was found about that exit as out of date. Call it after
// endProbeRuns, or a run from before could write it again.
func (s *Service) forgetDirect() {
	const target = model.ProbeDirect
	why := endedByNetwork.text()
	s.mu.Lock()
	p := &s.state.probe
	_, changed := p.addrs[target]
	delete(p.addrs, target)
	// A run that is going on began in the new network, and one that this
	// change has ended without a result says so already.
	if rep, ok := p.ip[target]; ok && !rep.Running && rep.Error != why {
		rep.Stale = why
		p.ip[target], changed = rep, true
	}
	for _, reports := range []map[string]model.UnlockReport{p.unlock, p.reach} {
		if rep, ok := reports[target]; ok && !rep.Running {
			rep.Stale = why
			reports[target], changed = rep, true
		}
	}
	if rep, ok := p.stable[target]; ok && !rep.Running && rep.Error != why {
		rep.Stale = why
		p.stable[target], changed = rep, true
	}
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicProbe)
	}
}

// endProbe voids r, settles what it leaves unfinished and cancels its
// requests. It also closes a run that is complete, with nothing left to
// settle. The second call does nothing.
func (s *Service) endProbe(r *probeRun, why ending) {
	note, detail := why.text(), ""
	if why != endedByUser {
		detail = note
	}
	s.mu.Lock()
	p := &s.state.probe
	if !p.runs[r] {
		s.mu.Unlock()
		return
	}
	delete(p.runs, r)
	if p.main == r {
		p.main = nil
	}
	now := s.d.now()
	if rep, ok := p.ip[r.target]; ok && r.ip && rep.Running {
		for i := range rep.Sources {
			if rep.Sources[i].Status == model.SourcePending {
				rep.Sources[i].Status, rep.Sources[i].Detail = model.SourceCanceled, detail
			}
		}
		for i := range rep.Addresses {
			rep.Addresses[i].Registry = canceledRegistry(rep.Addresses[i].Registry)
		}
		if len(rep.Addresses) == 0 {
			rep.Error = note
			rep.LastKnown, rep.LastKnownAt = r.last, r.lastAt
		}
		rep.Running, rep.CheckedAt = false, now
		p.ip[r.target] = rep
	}
	for _, reports := range p.services(r) {
		if rep, ok := reports[r.target]; ok && rep.Running {
			failPending(rep.Results, note)
			rep.Running, rep.CheckedAt = false, now
			reports[r.target] = rep
		}
	}
	p.stopStability(r, note, now)
	leak := s.endLeakLocked(r.leakGen)
	s.mu.Unlock()
	r.cancel()
	s.em.emit(TopicProbe)
	if leak {
		s.em.emit(TopicNet)
	}
}

// ---- the run ----

func (s *Service) runProbe(r *probeRun, leakDomain string) {
	defer s.endProbe(r, endedByUser)
	if r.stability {
		s.runStability(r)
		return
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	if r.leak {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer s.elog.CatchPanic("background")
			ctx, cancel := context.WithTimeout(r.ctx, leakTimeout)
			defer cancel()
			_ = s.leakCheck(ctx, leakDomain, r) // busy: the other check's result will do
		}()
	}
	if network, ok := s.runProbeExit(r); ok && r.recorded() {
		s.recordRun(r, network)
	}
}

// runProbeExit is the part of r that goes through the exit. ok reports that
// it asked and came to its end, with an address or without, and that the
// result stands; network is where the direct exit was measured
// (directNetwork).
func (s *Service) runProbeExit(r *probeRun) (network string, ok bool) {
	if r.ip {
		s.readLocal(r)
	}
	ctx, cancel := context.WithTimeout(r.ctx, probeLockWait)
	locked := s.lockProbeExit(ctx)
	cancel()
	if !locked {
		if r.ctx.Err() != nil {
			return "", false
		}
		s.failProbe(r, errProbeGroupBusy)
		return "", false
	}
	defer s.probeExitMu.Unlock()
	if r.ctx.Err() != nil {
		return "", false
	}
	client, err := s.probeClient(r.ctx, r.target)
	if err != nil {
		s.failProbe(r, err)
		return "", false
	}
	defer client.CloseIdleConnections()
	client, seen := watchTraffic(client)
	network = s.directNetwork(r)

	if r.ip {
		s.probeAddress(r, client)
	}
	// Without an address the services are asked all the same: most sources of
	// it are Cloudflare's and fail together, which says nothing about others.
	var wg sync.WaitGroup
	if r.ip && r.ctx.Err() == nil {
		wg.Go(func() {
			if r.online {
				s.probeDepth(r, client)
			}
			s.finishIP(r)
		})
	}
	if r.unlock {
		wg.Go(func() { s.probeServices(r, client, runUnlockChecks, unlockChecks, unlockReports) })
	}
	if r.reach {
		wg.Go(func() { s.probeServices(r, client, runReachChecks, reachChecks, reachReports) })
	}
	wg.Wait()
	s.settleSources(r)
	if r.ip && r.unlock && seen.sent.Load() && !seen.answered.Load() {
		s.reportDead(r)
	}
	if err := s.directLost(r.target); err != nil {
		s.retractProbe(r, err)
		return "", false
	}
	if s.directNetwork(r) != network {
		network = "" // it changed meanwhile: there is no telling which one this was
	}
	return network, seen.sent.Load() && r.ctx.Err() == nil
}

// traffic notes whether the requests of a client were sent and whether any
// of them was answered at all.
type traffic struct {
	base           http.RoundTripper
	sent, answered atomic.Bool
}

// watchTraffic returns client with its traffic noted.
func watchTraffic(client *http.Client) (*http.Client, *traffic) {
	t := &traffic{base: client.Transport}
	if t.base == nil {
		t.base = http.DefaultTransport
	}
	c := *client
	c.Transport = t
	return &c, t
}

func (t *traffic) RoundTrip(r *http.Request) (*http.Response, error) {
	t.sent.Store(true)
	resp, err := t.base.RoundTrip(r)
	if err == nil {
		t.answered.Store(true)
	}
	return resp, err
}

// probeClient chooses the path to target for a whole run. The caller holds
// probeExitMu.
func (s *Service) probeClient(ctx context.Context, target string) (*http.Client, error) {
	if target == model.ProbeDirect {
		return s.d.directProbe(ctx, probeClientTimeout)
	}
	s.mu.Lock()
	port := s.state.probePort
	s.mu.Unlock()
	if port == 0 {
		return nil, errProbePort
	}
	ctx, cancel := context.WithTimeout(ctx, ctrlTimeout)
	defer cancel()
	if err := s.d.ctrl.SelectProxy(ctx, probeGroup, s.probeMember(target)); err != nil {
		return nil, fmt.Errorf(i18n.T("切换探测节点「%s」失败：%v"), target, err)
	}
	return s.d.httpVia(port, probeClientTimeout), nil
}

// directLost reports why the requests of a finished direct run may have
// left through the tunnel after all: on iOS the user can turn it on in the
// system's settings at any moment (phoneProbe). It is asked after a run
// that was stopped too, since that one keeps its results. A desktop's
// client is bound to the interface and cannot be captured.
func (s *Service) directLost(target string) error {
	if target != model.ProbeDirect || !onPhone() {
		return nil
	}
	ctx, cancel := s.svcCtx(tunnelStatusTimeout)
	defer cancel()
	_, err := s.d.directProbe(ctx, probeClientTimeout)
	return err
}

// serviceReports picks a table's reports from the state: unlockReports or
// reachReports.
type serviceReports func(p *probeState) map[string]model.UnlockReport

func unlockReports(p *probeState) map[string]model.UnlockReport { return p.unlock }
func reachReports(p *probeState) map[string]model.UnlockReport  { return p.reach }

// services are the reports of the tables r runs.
func (p *probeState) services(r *probeRun) (out []map[string]model.UnlockReport) {
	if r.unlock {
		out = append(out, p.unlock)
	}
	if r.reach {
		out = append(out, p.reach)
	}
	return out
}

// runChecks is runUnlockChecks or runReachChecks.
type runChecks func(ctx context.Context, client *http.Client, checks []unlockCheck, public func(netip.Addr) bool, onResult func(i int, r model.UnlockResult)) []model.UnlockResult

// probeServices runs a table of services.
func (s *Service) probeServices(r *probeRun, client *http.Client, run runChecks, checks []unlockCheck, to serviceReports) {
	if r.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.ctx, probeUnlockTimeout)
	defer cancel()
	run(ctx, client, checks, s.publicAddr, func(i int, res model.UnlockResult) {
		s.updateServices(r, to, func(rep *model.UnlockReport) {
			rep.Results[i] = res
			rep.Done++
		})
	})
	s.updateServices(r, to, func(rep *model.UnlockReport) {
		rep.Running, rep.CheckedAt = false, s.d.now()
	})
}

// readLocal reads what this machine knows before anything is asked: the
// age of the databases and the exit's address as last measured.
func (s *Service) readLocal(r *probeRun) {
	geoAt := fileTime(filepath.Join(s.workDir, "geoip.metadb"))
	// The core saves an updated ASN database under another name; the newer
	// file is the one in use (locate).
	asnAt := fileTime(filepath.Join(s.workDir, "GeoLite2-ASN.mmdb"))
	if at := fileTime(filepath.Join(s.workDir, "ASN.mmdb")); at.After(asnAt) {
		asnAt = at
	}
	r.work.Lock() // relist must not miss last
	defer r.work.Unlock()
	last, lastAt := s.lastKnownExit(r.target)
	s.updateIP(r, func(rep *model.IPReport) {
		rep.GeoAt, rep.ASNAt = geoAt, asnAt
		r.last, r.lastAt = last, lastAt
	})
}

// fileTime is when a file last changed, zero when there is none.
func fileTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// lastKnownExit is node's address in the exit cache, with local evidence
// only; nil when it was never measured. The direct exit is not cached.
func (s *Service) lastKnownExit(node string) (*model.ExitAddress, time.Time) {
	if node == model.ProbeDirect {
		return nil, time.Time{}
	}
	s.mu.Lock()
	info := s.state.exits[node]
	s.mu.Unlock()
	if info.Source != model.LocateProbe {
		info = s.d.loc.Guess(node) // a node no route uses is only in the locator's cache
	}
	if info.Source != model.LocateProbe || info.Exit.IP == "" {
		return nil, time.Time{}
	}
	a := ipquality.LocalOnly(info.Exit.IP, s.localEvidence(info.Exit.IP))
	return &a, info.MeasuredAt
}

// errNoAddress is the report's error when no source gave an address: what
// became of each one asked.
func errNoAddress(facts []model.SourceFact) error {
	return errors.New(i18n.Tf("没有取得出口地址：%s", failures(facts)))
}
