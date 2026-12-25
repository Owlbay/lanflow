package fake

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

// Sample data for 更多服务, 三轮复测 and 历史 of the 检测 page. The Show
// functions put a state there without a run, as ShowProbe does.

// ReachSample is a state of 更多服务.
type ReachSample int

const (
	ReachNotRun     ReachSample = iota // 未检测
	ReachInProgress                    // 检测中: half of the services are still out
	ReachOK                            // all can be reached
	ReachMixed                         // every verdict and every reason there is
	ReachNoExit                        // the exit gave no address, nothing was asked
)

// ShowReach puts target's 更多服务 into state. It does not turn them on
// (Settings.Probe.MoreServices).
func (f *Fake) ShowReach(target string, state ReachSample) {
	f.mu.Lock()
	f.probeMapsLocked()
	delete(f.probe.Reach, target)
	if state != ReachNotRun {
		f.probe.Reach[target] = sampleReach(target, state, cmp.Or(f.probe.IP[target].Round, f.nextRoundLocked()))
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
}

// fakeReach is the sample table of 更多服务: what a node reaches when all is
// well, or with mixed one of each verdict.
func fakeReach(mixed bool) []model.UnlockResult {
	names := []string{"GitHub", "GitHub Copilot", "Docker Hub", "npm", "PyPI", "Google AI Studio", "Google 接口", "Apple 联网检查"}
	out := make([]model.UnlockResult, len(names))
	for i, name := range names {
		out[i] = model.UnlockResult{Service: name, Status: model.UnlockReachable, Millis: 140 + len(name)*13}
	}
	if mixed {
		set := func(i int, status, note string) { out[i].Status, out[i].Note = status, note }
		set(1, model.UnlockUnknown, i18n.T("拒绝访问，原因不明"))
		set(2, model.UnlockLimited, "")
		set(3, model.UnlockNo, i18n.T("因法律原因不可用"))
		set(4, model.UnlockChallenge, "")
		set(5, model.UnlockNo, i18n.T("疑似地区受限"))
		set(6, model.UnlockError, i18n.T("超时"))
		out[6].Millis = 10000
		set(7, model.UnlockUnknown, i18n.T("页面内容不符，可能已改版"))
	}
	return out
}

func pendingReach() []model.UnlockResult {
	out := fakeReach(false)
	for i := range out {
		out[i] = model.UnlockResult{Service: out[i].Service, Status: model.UnlockPending}
	}
	return out
}

func sampleReach(target string, state ReachSample, round uint64) model.UnlockReport {
	rep := model.UnlockReport{Target: target, Round: round, Results: fakeReach(state == ReachMixed), CheckedAt: time.Now()}
	switch state {
	case ReachInProgress:
		rep.Running, rep.CheckedAt = true, time.Time{}
		copy(rep.Results[4:], pendingReach()[4:])
		rep.Done = 4
	case ReachNoExit:
		rep.Results = pendingReach()
		for i := range rep.Results {
			rep.Results[i].Status, rep.Results[i].Note = model.UnlockError, i18n.T("连接失败")
		}
	default:
		rep.Done = len(rep.Results)
	}
	giveEvidence(rep.Results, "") // none of them shows an address
	return rep
}

// ProbeReach fills the sample verdicts of 更多服务 for target: all reachable.
func (f *Fake) ProbeReach(target string) error {
	if err := f.probeTarget(target); err != nil {
		return err
	}
	f.mu.Lock()
	round := f.nextRoundLocked()
	f.probe.Reach[target] = model.UnlockReport{Target: target, Round: round, Running: true, Results: pendingReach()}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	f.wait()
	f.mu.Lock()
	f.probe.Reach[target] = sampleReach(target, ReachOK, round)
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	return nil
}

// StabilityState is a state of 三轮复测.
type StabilityState int

const (
	StabilityNotRun     StabilityState = iota // 未检测
	StabilityInProgress                       // 复测中: two rounds are done, the third is waited for
	StabilitySteady                           // three rounds, one address
	StabilityChanged                          // three rounds, the address changed once
	StabilityOneFailed                        // the second round failed, the others saw one address
	StabilityFamilies                         // three rounds of an exit with IPv6 and IPv4, the second saw its IPv4: no change
	StabilityFailed                           // no round got an address
	StabilityStopped                          // stopped after the first round
)

// ShowStability puts target's 三轮复测 into state. StabilityInProgress stays
// until StopProbe.
func (f *Fake) ShowStability(target string, state StabilityState) {
	f.mu.Lock()
	f.probeMapsLocked()
	f.probeGen++
	f.probe.Run = model.ProbeRun{}
	delete(f.probe.Stability, target)
	ip := sampleIP(target)
	round := func(n int, ips ...string) model.StabilitySample {
		sm := model.StabilitySample{At: time.Now().Add(time.Duration(n-3) * 15 * time.Second), OK: len(ips) > 0, IPs: ips}
		if sm.OK {
			sm.Millis = 200 + n*17
		}
		return sm
	}
	rep := model.StabilityReport{Target: target, CheckedAt: time.Now()}
	switch state {
	case StabilityInProgress:
		rep.Running, rep.CheckedAt = true, time.Time{}
		rep.Samples = []model.StabilitySample{round(1, ip), round(2, ip)}
		f.probe.Run = model.ProbeRun{Target: target, Running: true}
	case StabilitySteady:
		rep.Samples = []model.StabilitySample{round(1, ip), round(2, ip), round(3, ip)}
	case StabilityChanged:
		rep.Samples = []model.StabilitySample{round(1, ip), round(2, ip), round(3, otherIP)}
	case StabilityOneFailed:
		rep.Samples = []model.StabilitySample{round(1, ip), round(2), round(3, ip)}
	case StabilityFamilies:
		rep.Samples = []model.StabilitySample{round(1, sampleIPv6), round(2, ip), round(3, sampleIPv6)}
	case StabilityFailed:
		rep.Samples = []model.StabilitySample{round(1), round(2), round(3)}
		rep.Error = i18n.Tf("没有取得出口地址：%s", "Cloudflare: "+i18n.T("超时")+"; ipify: "+i18n.T("超时"))
	case StabilityStopped:
		rep.Samples = []model.StabilitySample{round(1, ip)}
		rep.Error = i18n.T("已停止")
	}
	if state != StabilityNotRun {
		f.probe.Stability[target] = rep
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
}

// otherIP is a second address of the samples.
const otherIP = "104.28.157.42"

func sampleIP(target string) string {
	return sampleReport(target, ProbeOneAddress, model.ProbeSettings{}, false).Addresses[0].IP
}

// ProbeStability shows three rounds with one address, a delay apart.
func (f *Fake) ProbeStability(target string) error {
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
	f.probe.Run = model.ProbeRun{Target: target, Running: true}
	f.probe.Stability[target] = model.StabilityReport{Target: target, Running: true}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	run := func() {
		ip := sampleIP(target)
		for i := range 3 {
			f.wait()
			f.mu.Lock()
			live := f.probeGen == gen
			if live {
				rep := f.probe.Stability[target]
				rep.Samples = append(slices.Clone(rep.Samples), model.StabilitySample{At: time.Now(), OK: true, IPs: []string{ip}, Millis: 217 + i*17})
				if i == 2 {
					rep.Running, rep.CheckedAt = false, time.Now()
					f.probe.Run = model.ProbeRun{}
				}
				f.probe.Stability[target] = rep
				f.recordLocked(target, false)
			}
			f.mu.Unlock()
			if !live {
				return
			}
			f.emit(app.TopicProbe)
		}
	}
	if f.Delay == 0 {
		run()
	} else {
		go run()
	}
	return nil
}

// HistorySample is a state of 历史.
type HistorySample int

const (
	HistoryEmpty          HistorySample = iota // no records
	HistorySteady                              // 37 checks in 22 days, one failed, one address
	HistoryChanged                             // the address changed twice, ASN and type once
	HistoryTwoNetworks                         // direct: another address in each of two networks, no change within one
	HistoryApart                               // direct: one check in each of two networks, nothing to compare
	HistoryUnknownNetwork                      // direct: one check at home, three in networks that are not known
	HistoryFamilies                            // one IPv6 and one IPv4 address, and types judged with and without IPQuery: no change
	HistoryOnce                                // one check today
	HistoryApartFamilies                       // direct: at home once by IPv4 and once by IPv6, once in another network, nothing to compare
	HistoryApartUnknown                        // direct: at home once by IPv4 and once by IPv6, once in a network that is not known, nothing to compare
)

// ShowHistory replaces target's records. It does not turn recording on
// (Settings.Probe.History): records may exist while it is off.
func (f *Fake) ShowHistory(target string, state HistorySample) {
	f.mu.Lock()
	if f.probeHist == nil {
		f.probeHist = map[string][]histItem{}
	}
	delete(f.probeHist, target)
	checks := map[HistorySample]int{HistorySteady: 37, HistoryChanged: 24, HistoryTwoNetworks: 12, HistoryApart: 2, HistoryUnknownNetwork: 4, HistoryFamilies: 16, HistoryOnce: 1, HistoryApartFamilies: 3, HistoryApartUnknown: 3}[state]
	ago := 22 * 24 * time.Hour
	switch state {
	case HistoryApart, HistoryUnknownNetwork, HistoryOnce, HistoryApartFamilies, HistoryApartUnknown:
		ago = 20 * time.Hour
	}
	start := time.Now().Add(-ago)
	var out []histItem
	for i := range checks {
		r := histItem{ip: sampleIP(target), HistoryPoint: model.HistoryPoint{
			At: start.Add(ago * time.Duration(i) / time.Duration(checks)), OK: true,
			ASN: "AS20473", Country: sampleCountry(target), Kind: model.IPKindDatacenter, IPPure: new(42), IPQuery: new(0),
		}, kindFrom: "ASN,IPPure,IPQuery"}
		switch {
		case state == HistorySteady && i == 30:
			r = histItem{HistoryPoint: model.HistoryPoint{At: r.At}}
		case state == HistoryChanged && i >= 20:
			r.ip, r.ASN, r.Kind, r.IPPure = "151.101.65.7", "AS54113", model.IPKindConflict, new(67)
		case state == HistoryChanged && i >= 9:
			r.ip, r.IPPure, r.kindFrom = otherIP, nil, "ASN,IPQuery" // IPPure did not answer
		case state == HistoryTwoNetworks:
			r.ASN, r.Kind, r.IPPure = "AS4134", model.IPKindResidential, new(8)
			if r.network = i / 3 % 2; r.network == 1 {
				r.ip = "114.88.12.7"
			}
		case state == HistoryApart && i == 1:
			r.network, r.ip = 1, "114.88.12.7"
		case state == HistoryUnknownNetwork && i > 0:
			r.network, r.ip = networkUnknown, [...]string{"114.88.12.7", "114.88.12.9"}[i%2]
		case (state == HistoryApartFamilies || state == HistoryApartUnknown) && i == 1:
			r.ip = sampleIPv6
		case state == HistoryApartFamilies && i == 2:
			r.network, r.ip = 1, "114.88.12.7"
		case state == HistoryApartUnknown && i == 2:
			r.network = networkUnknown
		case state == HistoryFamilies:
			r.ip, r.Kind = sampleIPv6, model.IPKindMobile
			if i%4 == 1 {
				r.ip = sampleIP(target)
			}
			if i%5 == 2 { // IPQuery did not answer
				r.Kind, r.IPQuery, r.kindFrom = model.IPKindResidential, nil, "ASN,IPPure"
			}
		}
		out = append(out, r)
	}
	if len(out) > 0 {
		f.probeHist[target] = out
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
}

// networkUnknown is the histItem.network of a check whose network was not
// found out.
const networkUnknown = -1

// histItem is one recorded check; its Addr and Family are given when read.
type histItem struct {
	model.HistoryPoint
	ip       string
	network  int    // of the direct connection
	kindFrom string // what its Kind was judged from, sorted
}

// recordLocked adds what the last check of target found to the history when
// that is on; a round of ProbeStability (full false) knows neither the type
// nor the scores.
func (f *Fake) recordLocked(target string, full bool) {
	if !f.set.Probe.History {
		return
	}
	if f.probeHist == nil {
		f.probeHist = map[string][]histItem{}
	}
	rep := sampleReport(target, ProbeOneAddress, f.set.Probe, true)
	a := rep.Addresses[0]
	r := histItem{ip: a.IP, HistoryPoint: model.HistoryPoint{At: time.Now(), OK: true, ASN: a.Local.ASN, Country: sampleCountry(target)}}
	if full {
		from, _ := ipquality.KindSources(a, rep.Sources)
		slices.Sort(from)
		r.Kind, r.kindFrom = a.Kind, strings.Join(from, ",")
		for _, s := range rep.Sources {
			switch s.Source {
			case model.SourceIPPure:
				r.IPPure = s.Score
			case model.SourceIPQuery:
				r.IPQuery = s.Score
			}
		}
	}
	f.probeHist[target] = append(f.probeHist[target], r)
}

// ProbeHistory sums up the records as package probehist does.
func (f *Fake) ProbeHistory(target string) model.ProbeHistory {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := model.ProbeHistory{Enabled: f.set.Probe.History}
	type group struct{ network, family int }
	type seen struct {
		histItem
		kinds map[string]string // by kindFrom
	}
	addrs, networks, last := map[string]int{}, map[int]bool{}, map[group]*seen{}
	for _, r := range f.probeHist[target] {
		if h.Samples == 0 {
			h.First = r.At
		}
		h.Last = r.At
		h.Samples++
		if r.OK {
			h.Valid++
			r.Family = 4
			if strings.Contains(r.ip, ":") {
				r.Family = 6
			}
			if addrs[r.ip] == 0 {
				addrs[r.ip] = len(addrs) + 1
				if r.Family == 6 {
					h.DistinctIPv6++
				} else {
					h.DistinctIPv4++
				}
			}
			r.Addr = addrs[r.ip]
			networks[r.network] = true
			if r.network == networkUnknown { // compared with nothing
				h.UnknownNetwork++
				h.Recent = append(h.Recent, r.HistoryPoint)
				continue
			}
			g := group{r.network, r.Family}
			was := last[g]
			if was == nil {
				was = &seen{r, map[string]string{}}
				last[g] = was
			} else {
				h.Compared++
			}
			if r.ip != was.ip {
				h.IPChanges++
			}
			if r.ASN != was.ASN {
				h.ASNChanges++
			}
			was.histItem = r
			if r.Kind != "" {
				if kind := was.kinds[r.kindFrom]; kind != "" && kind != r.Kind {
					h.KindChanges++
					clear(was.kinds)
				}
				was.kinds[r.kindFrom] = r.Kind
			}
		}
		h.Recent = append(h.Recent, r.HistoryPoint)
	}
	if target == model.ProbeDirect {
		h.Networks = len(networks)
	}
	h.Recent = h.Recent[max(0, len(h.Recent)-20):]
	slices.Reverse(h.Recent)
	return h
}

// ClearProbeHistory forgets every record.
func (f *Fake) ClearProbeHistory() error {
	f.mu.Lock()
	f.probeHist = nil
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	return nil
}
