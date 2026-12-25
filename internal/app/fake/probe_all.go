package fake

import (
	"slices"
	"strings"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/locate"
	"lanflow/internal/model"
)

// ProbeSample is a state of the 检测 page its views are looked at in.
type ProbeSample int

const (
	ProbeNotRun        ProbeSample = iota // 未检测
	ProbeInProgress                       // 检测中: some sources and services are still out
	ProbeOneAddress                       // 单地址: every source saw the same address
	ProbeTwoAddresses                     // 两个地址: IPPure was reached over IPv6; both kinds of list hits
	ProbeSourcesFailed                    // 来源失败: no address, the one measured last is shown
	ProbeMixed                            // as ProbeOneAddress, and every verdict there is of a service
	ProbeLeakStale                        // as ProbeOneAddress, and the leak check is out of date
	ProbeStale                            // as ProbeOneAddress, and all about the exit is out of date
	ProbeLeakNotice                       // as ProbeOneAddress, and another program's TUN takes the traffic
	ProbeListsPending                     // as ProbeOneAddress, and the lists are still being downloaded
	ProbeWebExit                          // as ProbeOneAddress, and the website of Claude is reached from another address, in another country
)

// ShowProbe puts the results of target, and the leak check, into state
// without a run, 更多服务 included when they are on. ProbeInProgress stays
// until StopProbe. (ShowReach, ShowStability, ShowHistory: probe_more.go.)
func (f *Fake) ShowProbe(target string, state ProbeSample) {
	f.mu.Lock()
	f.probeMapsLocked()
	f.probeGen++
	f.probe.Run = model.ProbeRun{}
	if len(f.probe.IP[target].ListsPending) > 0 { // ProbeListsPending before
		f.listsAt = nil
	}
	round := f.nextRoundLocked()
	delete(f.probe.IP, target)
	delete(f.probe.Unlock, target)
	delete(f.probe.Reach, target)
	f.leak = model.LeakResult{}
	if state != ProbeNotRun {
		f.probe.IP[target] = inRound(sampleReport(target, state, f.set.Probe, true), round)
		f.probe.Unlock[target] = sampleUnlock(target, state, round)
		if f.set.Probe.MoreServices {
			f.probe.Reach[target] = sampleReach(target, map[ProbeSample]ReachSample{
				ProbeInProgress: ReachInProgress, ProbeOneAddress: ReachOK, ProbeTwoAddresses: ReachMixed, ProbeSourcesFailed: ReachNoExit, ProbeMixed: ReachMixed,
				ProbeLeakStale: ReachOK, ProbeStale: ReachOK, ProbeLeakNotice: ReachOK, ProbeListsPending: ReachOK, ProbeWebExit: ReachOK,
			}[state], round)
		}
		f.leak = model.LeakResult{Items: fakeLeakItems(f.st.TUN, ""), CheckedAt: time.Now()}
	}
	switch state {
	case ProbeInProgress:
		f.probe.Run = model.ProbeRun{Target: target, Running: true}
		f.leak = model.LeakResult{Checking: true}
	case ProbeLeakStale:
		f.leak.Stale = i18n.T("网络或设置已变化，请重新检测")
	case ProbeStale:
		f.outdateLocked(target, i18n.T("网络已变化，请重新检测"))
	case ProbeLeakNotice:
		f.leak.Notice = i18n.Tf("另一个 TUN（%s）正在接管本机流量。请先关闭那个软件的 TUN 再检测。", "utun4")
		for i := range f.leak.Items {
			it := &f.leak.Items[i]
			if it.Name == "DNS" || it.Name == model.LeakItemWebRTC {
				it.Status, it.Summary, it.Detail = model.LeakUnknown, i18n.T("由另一个 TUN 接管，未判断"), ""
			}
		}
	case ProbeListsPending:
		f.listsAt = map[string]time.Time{}
		rep := f.probe.IP[target]
		for _, id := range app.ProbeListIDs(f.set.Probe) {
			f.listsAt[id] = time.Time{}
			rep.ListsPending = append(rep.ListsPending, id)
		}
		for i := range rep.Addresses {
			rep.Addresses[i].Lists, rep.Addresses[i].ListsChecked = nil, nil
		}
		f.probe.IP[target] = rep
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe, app.TopicNet)
}

// outdateLocked marks all there is about target as out of date.
func (f *Fake) outdateLocked(target, why string) {
	ip := f.probe.IP[target]
	ip.Stale = why
	f.probe.IP[target] = ip
	for _, m := range []map[string]model.UnlockReport{f.probe.Unlock, f.probe.Reach} {
		if rep, ok := m[target]; ok {
			rep.Stale = why
			m[target] = rep
		}
	}
	if rep, ok := f.probe.Stability[target]; ok {
		rep.Stale = why
		f.probe.Stability[target] = rep
	}
}

// ProbeAll shows a run in progress and, after the usual delays, its result
// with one address: the 出口 IP and the leak check first, then the services.
// Without a delay it is all there on return.
func (f *Fake) ProbeAll(target, leakDomain string) error {
	if err := f.probeTarget(target); err != nil {
		return err
	}
	f.mu.Lock()
	if f.probe.Run.Running {
		f.mu.Unlock()
		return i18n.Error("已有一轮检测正在进行，请等它完成或先停止。")
	}
	f.probeGen++
	gen := f.probeGen
	set, tun := f.set.Probe, f.st.TUN
	leak := f.st.Core == model.CoreRunning && !f.leak.Checking
	f.probe.Run = model.ProbeRun{Target: target, Running: true}
	round := f.nextRoundLocked()
	f.probe.IP[target] = model.IPReport{Target: target, Round: round, Running: true, Sources: pendingFacts(set)}
	f.probe.Unlock[target] = model.UnlockReport{Target: target, Round: round, Running: true, Results: pendingUnlock()}
	if set.MoreServices {
		f.probe.Reach[target] = model.UnlockReport{Target: target, Round: round, Running: true, Results: pendingReach()}
	}
	if leak {
		f.leak.Checking = true
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe, app.TopicNet)

	step := func(fn func()) bool {
		f.wait()
		f.mu.Lock()
		live := f.probeGen == gen
		if live {
			fn()
		}
		f.mu.Unlock()
		if live {
			f.emit(app.TopicProbe, app.TopicNet)
		}
		return live
	}
	run := func() {
		if step(func() {
			f.probe.IP[target] = inRound(sampleReport(target, ProbeOneAddress, set, true), round)
			if leak {
				f.leak = model.LeakResult{Items: fakeLeakItems(tun, leakDomain), CheckedAt: time.Now()}
			}
		}) {
			step(func() {
				f.probe.Unlock[target] = sampleUnlock(target, ProbeOneAddress, round)
				if set.MoreServices {
					f.probe.Reach[target] = sampleReach(target, ReachOK, round)
				}
				f.recordLocked(target, true)
				f.probe.Run = model.ProbeRun{}
			})
		}
	}
	if f.Delay == 0 {
		run()
	} else {
		go run()
	}
	return nil
}

// StopProbe ends the run in progress as the service does: what is there
// stays, what is not is marked stopped.
func (f *Fake) StopProbe() error {
	f.mu.Lock()
	if !f.probe.Run.Running {
		f.mu.Unlock()
		return nil
	}
	target := f.probe.Run.Target
	f.probeGen++
	f.probe.Run = model.ProbeRun{}
	f.leak.Checking = false
	if rep := f.probe.IP[target]; rep.Running {
		rep.Sources = slices.Clone(rep.Sources)
		for i := range rep.Sources {
			if rep.Sources[i].Status == model.SourcePending {
				rep.Sources[i].Status = model.SourceCanceled
			}
		}
		if len(rep.Addresses) == 0 {
			rep.Error = i18n.T("已停止")
		}
		rep.Running, rep.CheckedAt = false, time.Now()
		f.probe.IP[target] = rep
	}
	for _, reports := range []map[string]model.UnlockReport{f.probe.Unlock, f.probe.Reach} {
		if rep := reports[target]; rep.Running {
			rep.Results = slices.Clone(rep.Results)
			for i := range rep.Results {
				if rep.Results[i].Status == model.UnlockPending {
					rep.Results[i].Status, rep.Results[i].Note = model.UnlockError, i18n.T("已停止")
				}
			}
			rep.Running, rep.CheckedAt = false, time.Now()
			reports[target] = rep
		}
	}
	if rep := f.probe.Stability[target]; rep.Running {
		rep.Running, rep.CheckedAt, rep.Error = false, time.Now(), i18n.T("已停止")
		f.probe.Stability[target] = rep
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe, app.TopicNet)
	return nil
}

func sampleCountry(target string) string {
	if target != model.ProbeDirect {
		if x := exitOf(target); x.Place != nil {
			return x.Place.Country
		}
	}
	return "CN"
}

func pendingUnlock() []model.UnlockResult {
	out := fakeUnlock("US")
	for i := range out {
		out[i] = model.UnlockResult{Service: out[i].Service, Status: model.UnlockPending}
	}
	return out
}

func inRound(rep model.IPReport, round uint64) model.IPReport {
	rep.Round = round
	return rep
}

func sampleUnlock(target string, state ProbeSample, round uint64) model.UnlockReport {
	rep := model.UnlockReport{Target: target, Round: round, Results: fakeUnlock(sampleCountry(target)), CheckedAt: time.Now()}
	switch state {
	case ProbeInProgress:
		rep.Running, rep.CheckedAt = true, time.Time{}
		copy(rep.Results[4:], pendingUnlock()[4:])
		rep.Done = 4
	case ProbeSourcesFailed:
		for i := range rep.Results {
			rep.Results[i] = model.UnlockResult{Service: rep.Results[i].Service, Status: model.UnlockError, Note: i18n.T("连接失败")}
		}
	default:
		rep.Done = len(rep.Results)
	}
	if state == ProbeMixed {
		for i := range rep.Results {
			r := &rep.Results[i]
			switch r.Service {
			case "Claude":
				r.Status, r.Region = model.UnlockLimited, ""
			case "Disney+":
				r.Status, r.Region, r.Note, r.Millis = model.UnlockError, "", i18n.T("超时"), 10000
			case "TikTok":
				r.Status, r.Note = model.UnlockNo, i18n.T("所在地区不支持")
			case "Spotify":
				r.Status, r.Region = model.UnlockUnknown, ""
			case "Google 搜索":
				r.Status = model.UnlockChallenge
			}
		}
	}
	giveEvidence(rep.Results, sampleIP(target))
	if state == ProbeWebExit {
		r := &rep.Results[1] // Claude
		was := r.Region
		if r.Status, r.Region = model.UnlockYes, "US"; was == r.Region {
			r.Region = "JP"
		}
		r.Note = i18n.T("网页对检测程序要求人机验证，未确认能否打开")
		r.Evidence = sampleEvidence(*r, otherIP)
	}
	return rep
}

// sampleSources are the sources of a run in display order, with whether
// set has them on.
func sampleSources(set model.ProbeSettings) []struct {
	name string
	on   bool
} {
	return []struct {
		name string
		on   bool
	}{
		{model.SourceCloudflare, true}, {model.SourceIPQuery, set.IPQuery}, {model.SourceIPPure, set.IPPure},
		{model.SourceCloudflare4, set.DualStack}, {model.SourceCloudflare6, set.DualStack},
		{model.SourceRegistry, set.Registry}, {model.SourceRIPEstat, set.Registry}, {model.SourcePTR, set.Registry},
	}
}

func pendingFacts(set model.ProbeSettings) []model.SourceFact {
	var out []model.SourceFact
	for _, s := range sampleSources(set) {
		status := model.SourcePending
		if !s.on {
			status = model.SourceOff
		}
		out = append(out, model.SourceFact{Source: s.name, Status: status})
	}
	return out
}

// sampleIPv6 is the second address of ProbeTwoAddresses.
const sampleIPv6 = "2001:19f0:7001:2ab5:5400:4ff:fe3c:9d12"

// sampleReport is the 出口 IP report of target in state, its conclusions
// drawn by package ipquality as in the service. Without online only
// Cloudflare was asked.
func sampleReport(target string, state ProbeSample, set model.ProbeSettings, online bool) model.IPReport {
	now := time.Now()
	direct := target == model.ProbeDirect
	cc := sampleCountry(target)
	x := model.EndpointInfo{IP: "45.76.211.38", ASN: "AS20473", ISP: "Vultr", Place: &model.Place{Country: "US", City: "美国"}}
	if direct {
		x = *(*Fake)(nil).You()
		x.BoundIface = ""
	}

	// What each source says when all goes well.
	timing := func(first int) *model.Timing {
		if direct {
			return &model.Timing{TCP: 9, TLS: 21, Setup: 30, FirstByte: first, Total: 32 + first}
		}
		return &model.Timing{ViaNode: true, Setup: 148, FirstByte: first, Total: 150 + first}
	}
	ok := func(source, ip string, first int) model.SourceFact {
		return model.SourceFact{Source: source, Status: model.SourceOK, IP: ip, Timing: timing(first), Millis: timing(first).Total, RecentOK: 6, RecentTotal: 6}
	}
	colo := sampleColos[cc]
	cf := ok(model.SourceCloudflare, x.IP, 64)
	cf.Country, cf.Colo = cc, colo
	cf4 := ok(model.SourceCloudflare4, x.IP, 61)
	cf4.Country, cf4.Colo = cc, colo
	cf6 := model.SourceFact{Source: model.SourceCloudflare6, Status: model.SourceFailed, Millis: 212, RecentTotal: 6}
	query := ok(model.SourceIPQuery, x.IP, 236)
	query.Country, query.City, query.TimeZone = cc, "Tokyo", "Asia/Tokyo"
	if cc != "JP" {
		query.City, query.TimeZone = "", ""
	}
	query.Datacenter, query.Mobile, query.VPN, query.Proxy, query.Tor = new(!direct), new(false), new(strings.HasPrefix(target, "美国")), new(false), new(false)
	query.Score = new(0)
	pure := ok(model.SourceIPPure, x.IP, 181)
	pure.Country, pure.Residential, pure.Broadcast = cc, new(direct), new(!direct)
	pure.Score = new(42)
	if direct {
		pure.Score = new(8)
	}
	rdap, routing, ptr := ok(model.SourceRegistry, "", 402), ok(model.SourceRIPEstat, "", 1730), model.SourceFact{Source: model.SourcePTR, Status: model.SourceOK, Millis: 34, RecentOK: 6, RecentTotal: 6}
	lists := app.ProbeListIDs(set) // all cover the address, and it is in none
	local := ipquality.Evidence{Info: x, ASNKind: locate.Kind(x.ASN, x.ISP), ListsChecked: lists}
	looked := local
	looked.Registry = sampleRegistry(direct, now)
	ev := map[string]ipquality.Evidence{x.IP: looked}
	plan := ipquality.Plan{Lists: lists, Registry: set.Registry}

	switch state {
	case ProbeInProgress:
		query = model.SourceFact{Source: model.SourceIPQuery, Status: model.SourcePending}
		cf4, cf6 = model.SourceFact{Source: model.SourceCloudflare4, Status: model.SourcePending}, model.SourceFact{Source: model.SourceCloudflare6, Status: model.SourcePending}
		rdap, routing, ptr = model.SourceFact{Source: model.SourceRegistry, Status: model.SourcePending}, model.SourceFact{Source: model.SourceRIPEstat, Status: model.SourcePending}, model.SourceFact{Source: model.SourcePTR, Status: model.SourcePending}
		e := ev[x.IP]
		e.Registry = nil
		ev[x.IP] = e
	case ProbeTwoAddresses:
		pure.IP, pure.Residential, pure.Broadcast = sampleIPv6, nil, new(false) // one field the source left out
		cf6 = ok(model.SourceCloudflare6, sampleIPv6, 70)
		cf6.Country, cf6.Colo = cc, colo
		e := ev[x.IP]
		e.Lists = []model.ListHit{{List: "tor"}, {List: "drop", Prefix: "45.76.208.0/21", Tags: []string{"SBL000000"}}}
		e.ListsChecked = []string{"tor", "aws", "google", "oracle", "cloudflare", "apple", "drop"}
		ev[x.IP] = e
		plan.Lists = e.ListsChecked
		// The Tor list holds IPv4 only.
		ev[sampleIPv6] = ipquality.Evidence{
			Info: model.EndpointInfo{IP: sampleIPv6, ASN: "AS20473", ISP: "Vultr"}, ASNKind: model.IPKindDatacenter,
			ListsChecked: []string{"aws", "google", "oracle", "cloudflare", "apple", "drop"},
			Registry:     &model.Registry{RDAPStatus: model.SourceTimeout, RoutingStatus: model.SourceOK, RPKIStatus: model.SourceOK, PTRStatus: model.SourceSkipped, RoutingAt: now, Prefix: "2001:19f0:7000::/38", Origins: []model.Origin{{ASN: "AS20473", RPKI: "unknown"}}},
		}
	case ProbeSourcesFailed:
		cf = model.SourceFact{Source: model.SourceCloudflare, Status: model.SourceTimeout, Millis: 8000, RecentOK: 5, RecentTotal: 6}
		query = model.SourceFact{Source: model.SourceIPQuery, Status: model.SourceLimited, Millis: 310, RecentOK: 5, RecentTotal: 6, RetryAt: now.Add(12 * time.Minute)}
		pure = model.SourceFact{Source: model.SourceIPPure, Status: model.SourcePaused, RecentOK: 2, RecentTotal: 5, RetryAt: now.Add(15 * time.Minute)}
		cf4, cf6 = model.SourceFact{Source: model.SourceCloudflare4, Status: model.SourceSkipped}, model.SourceFact{Source: model.SourceCloudflare6, Status: model.SourceSkipped}
		rdap, routing, ptr = model.SourceFact{Source: model.SourceRegistry, Status: model.SourceSkipped}, model.SourceFact{Source: model.SourceRIPEstat, Status: model.SourceSkipped}, model.SourceFact{Source: model.SourcePTR, Status: model.SourceSkipped}
	}

	facts := []model.SourceFact{cf, query, pure, cf4, cf6, rdap, routing, ptr}
	for i, s := range sampleSources(set) {
		if !s.on {
			facts[i] = model.SourceFact{Source: s.name, Status: model.SourceOff}
		}
	}
	if !set.Registry {
		for ip, e := range ev {
			e.Registry = nil
			ev[ip] = e
		}
	}
	if state == ProbeSourcesFailed {
		facts = slices.Insert(facts, 1, model.SourceFact{Source: model.SourceIpify, Status: model.SourceFailed, Millis: 95, RecentTotal: 1})
	}
	if !online {
		facts, plan.Registry = facts[:1], false
		ev[x.IP] = local
	}

	rep := model.IPReport{Target: target, GeoAt: now.Add(-3 * 24 * time.Hour), ASNAt: now.Add(-9 * 24 * time.Hour), CheckedAt: now}
	if state == ProbeSourcesFailed {
		last := ipquality.LocalOnly(x.IP, local)
		rep = model.IPReport{Target: target, GeoAt: rep.GeoAt, ASNAt: rep.ASNAt, CheckedAt: now, LastKnown: &last, LastKnownAt: now.Add(-3 * time.Hour),
			Error: i18n.Tf("没有取得出口地址：%s", "Cloudflare: "+i18n.T("超时")+"; ipify: "+i18n.T("连接失败")+"; IPQuery: "+i18n.T("限流")+"; IPPure: "+i18n.T("暂停中")+i18n.Tf("（%s 后再试）", pure.RetryAt.Format("15:04")))}
	}
	rep.Sources = facts
	rep.Addresses = ipquality.Merge(facts, ev)
	rep.Valid, rep.Planned = ipquality.Completeness(plan, facts, rep.Addresses)
	if state == ProbeInProgress {
		rep.Running, rep.CheckedAt = true, time.Time{}
		return rep
	}
	if state != ProbeSourcesFailed && !direct {
		rep.PathNote = exitOf(target).PathNote
		rep.DirectSame = new(false)
		for _, n := range []string{"东京 03", "东京 04"} {
			if cc == "JP" && n != target {
				rep.SameExit = append(rep.SameExit, n)
			}
		}
	}
	return rep
}

// sampleRegistry is the registration and routing of the sample exit.
func sampleRegistry(direct bool, now time.Time) *model.Registry {
	r := &model.Registry{
		RDAPStatus: model.SourceOK, RoutingStatus: model.SourceOK, RPKIStatus: model.SourceOK, PTRStatus: model.SourceOK,
		RDAPAt: now.Add(-26 * time.Hour), RoutingAt: now,
	}
	if direct {
		r.RIR, r.Name, r.Handle, r.Country, r.Range = "APNIC", "CHINANET-SH", "116.224.0.0 - 116.239.255.255", "CN", "116.224.0.0 - 116.239.255.255"
		r.Org = "China Telecom"
		r.Registered, r.Updated = time.Date(2007, 1, 24, 0, 0, 0, 0, time.UTC), time.Date(2021, 6, 15, 0, 0, 0, 0, time.UTC)
		r.Prefix, r.Origins = "116.224.0.0/12", []model.Origin{{ASN: "AS4812", RPKI: "unknown"}}
		r.PTRStatus = model.SourceFailed
		return r
	}
	// ARIN often leaves the country out: Country stays empty.
	r.RIR, r.Name, r.Handle, r.Org, r.Range = "ARIN", "CONSTANT", "NET-45-76-0-0-1", "The Constant Company, LLC", "45.76.0.0 - 45.77.255.255"
	r.Registered, r.Updated = time.Date(2015, 2, 17, 0, 0, 0, 0, time.UTC), time.Date(2022, 9, 20, 0, 0, 0, 0, time.UTC)
	r.Prefix, r.Origins = "45.76.208.0/20", []model.Origin{{ASN: "AS20473", RPKI: "valid"}, {ASN: "AS64500", RPKI: "invalid_asn"}}
	r.PTR = []string{"45.76.211.38.vultrusercontent.com"}
	return r
}
