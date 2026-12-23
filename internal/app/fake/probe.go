package fake

import (
	"slices"
	"strings"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/iplist"
	"lanflow/internal/model"
)

// The 检测 page's sample data: every probe finishes after the usual
// delay with plausible results, so the page can be worked on and tested
// without a core.

// Probe returns the sample state (copied).
func (f *Fake) Probe() model.ProbeState {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := model.ProbeState{IP: map[string]model.IPReport{}, Unlock: map[string]model.UnlockReport{}, Reach: map[string]model.UnlockReport{}, Stability: map[string]model.StabilityReport{}}
	for k, v := range f.probe.IP {
		v.Addresses = append([]model.ExitAddress(nil), v.Addresses...)
		v.Sources = append([]model.SourceFact(nil), v.Sources...)
		v.SameExit = append([]string(nil), v.SameExit...)
		v.Risk = append([]model.RiskInfo(nil), v.Risk...)
		v.SourceNames = append([]string(nil), v.SourceNames...)
		out.IP[k] = v
	}
	for k, v := range f.probe.Unlock {
		v.Results = append([]model.UnlockResult(nil), v.Results...)
		out.Unlock[k] = v
	}
	for k, v := range f.probe.Reach {
		v.Results = slices.Clone(v.Results)
		out.Reach[k] = v
	}
	for k, v := range f.probe.Stability {
		v.Samples = slices.Clone(v.Samples)
		out.Stability[k] = v
	}
	out.Run = f.probe.Run
	return out
}

func (f *Fake) probeTarget(target string) error {
	if target == "" {
		return i18n.Error("请选择要检测的出口。")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if target != model.ProbeDirect && f.st.Core != model.CoreRunning {
		return i18n.Error("内核未启动。请先启动内核。")
	}
	f.probeMapsLocked()
	return nil
}

func (f *Fake) probeMapsLocked() {
	if f.probe.IP == nil {
		f.probe.IP = map[string]model.IPReport{}
		f.probe.Unlock = map[string]model.UnlockReport{}
		f.probe.Reach = map[string]model.UnlockReport{}
		f.probe.Stability = map[string]model.StabilityReport{}
	}
}

// ProbeIP fills a sample report: the direct connection is a residential
// 中国电信 address, nodes get the exit of exitOf; online adds both sources.
func (f *Fake) ProbeIP(target string, online bool) error {
	if err := f.probeTarget(target); err != nil {
		return err
	}
	f.mu.Lock()
	f.probe.IP[target] = model.IPReport{Target: target, Running: true}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	f.wait()
	f.mu.Lock()
	f.probe.IP[target] = sampleReport(target, ProbeOneAddress, f.set.Probe, online)
	if online {
		f.recordLocked(target, true)
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	return nil
}

// legacyReport fills the single-address fields the page reads until it
// shows Addresses.
func legacyReport(target string, online bool) model.IPReport {
	rep := model.IPReport{Target: target, SourceNames: []string{"Cloudflare trace", "GeoLite2-ASN / GeoIP"}, CheckedAt: time.Now()}
	if target == model.ProbeDirect {
		you := (*Fake)(nil).You()
		rep.IP, rep.Place, rep.ASN, rep.Org = you.IP, you.Place, you.ASN, you.ISP
		rep.Kind, rep.Native, rep.DBCountry = model.IPKindResidential, model.NativeYes, "CN"
		if online {
			rep.Risk = []model.RiskInfo{
				{Source: model.SourceIPQuery, HasFlags: true, RegionOfBlock: "CN"},
				{Source: "ippure.com", HasScore: true, Score: 8, Residential: true, HasBroadcast: true, RegionOfBlock: "CN"},
			}
		}
	} else {
		x := exitOf(target)
		rep.IP, rep.Place, rep.ASN, rep.Org, rep.Colo = x.Exit.IP, x.Place, x.Exit.ASN, x.Exit.ISP, x.Colo
		rep.Kind = model.IPKindDatacenter
		rep.DBCountry = "US"
		if x.Place != nil {
			rep.Native = model.NativeBroadcast
		}
		if online {
			rep.Risk = []model.RiskInfo{
				{Source: model.SourceIPQuery, HasFlags: true, Hosting: true, Proxy: strings.HasPrefix(target, "美国"), RegionOfBlock: "US"},
				{Source: "ippure.com", HasScore: true, Score: 42, HasBroadcast: true, Broadcast: true, RegionOfBlock: "US"},
			}
			rep.NativeWhy = i18n.Tf("%s 判定", "ippure.com")
		}
	}
	if online {
		for _, r := range rep.Risk {
			rep.SourceNames = append(rep.SourceNames, r.Source)
		}
	}
	return rep
}

// fakeUnlock is the sample verdict table for an exit in country cc.
func fakeUnlock(cc string) []model.UnlockResult {
	yes := func(name, region string) model.UnlockResult {
		return model.UnlockResult{Service: name, Status: model.UnlockYes, Region: region, Millis: 180 + len(name)*17}
	}
	out := []model.UnlockResult{
		yes("ChatGPT", cc), yes("Claude", cc), yes("Gemini", ""),
		{Service: "Netflix", Status: model.UnlockPartial, Region: cc, Note: i18n.T("仅自制剧"), Millis: 640},
		yes("YouTube Premium", cc),
		yes("Disney+", cc), yes("TikTok", cc), yes("Spotify", cc),
		yes("Google 搜索", ""), {Service: "Bing", Status: model.UnlockYes, Region: cc, Note: i18n.T("国际版"), Millis: 120},
	}
	if cc == "CN" {
		for i := range out {
			out[i].Status, out[i].Note = model.UnlockNo, i18n.T("所在地区不支持")
			if out[i].Service == "Bing" {
				out[i].Status, out[i].Note = model.UnlockYes, i18n.T("跳转到国内版 cn.bing.com")
			}
		}
	}
	if cc == "HK" {
		out[0] = model.UnlockResult{Service: "ChatGPT", Status: model.UnlockNo, Region: cc, Note: i18n.T("所在地区不支持"), Millis: 300}
	}
	return out
}

// sampleLists are the network lists as they are when turned on.
var sampleLists = []model.ProbeList{
	{ID: iplist.Tor, Group: iplist.GroupNetwork, Entries: 1353, Size: 12 << 10},
	{ID: iplist.AWS, Group: iplist.GroupNetwork, Entries: 17993, Size: 265 << 10},
	{ID: iplist.Google, Group: iplist.GroupNetwork, Entries: 1169, Size: 13 << 10},
	{ID: iplist.Oracle, Group: iplist.GroupNetwork, Entries: 1345, Size: 20 << 10},
	{ID: iplist.Cloudflare, Group: iplist.GroupNetwork, Entries: 22, Size: 1 << 10},
	{ID: iplist.DROP, Group: iplist.GroupDROP, Entries: 2367, Size: 46 << 10, Copyright: "(c) 2026 The Spamhaus Project SLU"},
	{ID: iplist.Apple, Group: iplist.GroupRelay, Entries: 285229, Size: 5734 << 10},
}

// ProbeLists returns the sample lists; those that are on were updated five
// hours ago, or by UpdateProbeLists.
func (f *Fake) ProbeLists() []model.ProbeList {
	f.mu.Lock()
	defer f.mu.Unlock()
	on := app.ProbeListIDs(f.set.Probe)
	out := slices.Clone(sampleLists)
	for i, l := range out {
		if !slices.Contains(on, l.ID) {
			out[i] = model.ProbeList{ID: l.ID, Group: l.Group}
			continue
		}
		at, asked := f.listsAt[l.ID]
		out[i].Enabled, out[i].Updating = true, asked && at.IsZero()
		if at.IsZero() {
			at = time.Now().Add(-5 * time.Hour)
		}
		out[i].UpdatedAt = at
		if l.ID != iplist.Cloudflare && l.ID != iplist.Apple { // these do not say
			out[i].PublishedAt = at.Add(-2 * time.Hour)
		}
	}
	return out
}

// UpdateProbeLists makes the lists that are on up to date after the usual
// delay.
func (f *Fake) UpdateProbeLists(ids []string) error {
	f.mu.Lock()
	on := app.ProbeListIDs(f.set.Probe)
	if len(ids) > 0 {
		on = slices.DeleteFunc(on, func(id string) bool { return !slices.Contains(ids, id) })
	}
	if len(on) == 0 {
		f.mu.Unlock()
		return i18n.Error("没有已启用的名单可以更新。")
	}
	if f.listsAt == nil {
		f.listsAt = map[string]time.Time{}
	}
	for _, id := range on {
		f.listsAt[id] = time.Time{}
	}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	run := func() {
		f.wait()
		f.mu.Lock()
		for _, id := range on {
			f.listsAt[id] = time.Now()
		}
		f.mu.Unlock()
		f.emit(app.TopicProbe)
	}
	if f.Delay == 0 {
		run()
	} else {
		go run()
	}
	return nil
}

// ProbeUnlock fills the sample verdicts for target.
func (f *Fake) ProbeUnlock(target string) error {
	if err := f.probeTarget(target); err != nil {
		return err
	}
	results := fakeUnlock(sampleCountry(target))
	pending := make([]model.UnlockResult, len(results))
	for i, r := range results {
		pending[i] = model.UnlockResult{Service: r.Service, Status: model.UnlockPending}
	}
	f.mu.Lock()
	f.probe.Unlock[target] = model.UnlockReport{Target: target, Running: true, Results: pending}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	f.wait()
	f.mu.Lock()
	f.probe.Unlock[target] = model.UnlockReport{Target: target, Results: results, Done: len(results), CheckedAt: time.Now()}
	f.mu.Unlock()
	f.emit(app.TopicProbe)
	return nil
}
