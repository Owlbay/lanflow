package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/locate"
	"lanflow/internal/model"
)

// 检测 page (docs/design.md §5.7 延伸): what an exit looks like from the
// outside, modelled on sites such as ippure.com, but measured by Lanflow
// itself and only when the user presses the button. Two probes, each
// kept in state.probe and published through TopicProbe as it progresses:
//
//   - IP 纯净度 (ProbeIP): the exit's address, place, ASN and kind from
//     the Cloudflare trace and the bundled databases (never a third
//     party); with online = true also the two free, keyless reputation
//     sources ip-api.com (proxy / hosting / mobile flags) and ippure.com
//     (fraud score, residential, broadcast), each labelled by name.
//   - 解锁检测 (ProbeUnlock): the service table of unlock.go through the
//     exit.
//
// A node is reached the way exits.go probes do: selected in the hidden
// LANFLOW-PROBE group and requested through the core's probe listener;
// the direct connection uses a plain client. One exit probe runs at a
// time (probeExitMu) so two of them never fight over the probe group.

const (
	probeIPTimeout     = 40 * time.Second
	probeUnlockTimeout = 30 * time.Second
	probeOnlineTimeout = 10 * time.Second

	ipAPIURL  = "http://ip-api.com/json/?fields=status,message,query,countryCode,isp,org,as,asname,mobile,proxy,hosting"
	ippureURL = "https://my.ippure.com/v1/info"

	srcTrace  = "Cloudflare trace"
	srcGeoDB  = "GeoLite2-ASN / GeoIP"
	srcIPAPI  = "ip-api.com"
	srcIppure = "ippure.com"
)

var (
	errProbeBusy   = i18n.Error("这个出口正在检测中，请稍候。")
	errProbePort   = i18n.Error("探测端口不可用")
	errProbeNoNode = i18n.Error("请选择要检测的出口。")
)

// probeState is the 检测 page's part of Service.state (guarded by mu).
type probeState struct {
	ip     map[string]model.IPReport
	unlock map[string]model.UnlockReport
}

// Probe returns the state of every probe (copied).
func (s *Service) Probe() model.ProbeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.state.probe
	out := model.ProbeState{IP: make(map[string]model.IPReport, len(p.ip)), Unlock: make(map[string]model.UnlockReport, len(p.unlock))}
	for k, v := range p.ip {
		v.Risk = append([]model.RiskInfo(nil), v.Risk...)
		v.SourceNames = append([]string(nil), v.SourceNames...)
		out.IP[k] = v
	}
	for k, v := range p.unlock {
		v.Results = append([]model.UnlockResult(nil), v.Results...)
		out.Unlock[k] = v
	}
	return out
}

// exitClient prepares the HTTP path to target: the node selected in the
// probe group and a client through the probe listener, or a direct
// client. The caller holds probeExitMu.
func (s *Service) exitClient(ctx context.Context, target string, timeout time.Duration) (*http.Client, error) {
	if target == model.ProbeDirect {
		return s.d.httpDirect(timeout), nil
	}
	s.mu.Lock()
	port := s.state.probePort
	s.mu.Unlock()
	if port == 0 {
		return nil, errProbePort
	}
	if err := s.d.ctrl.SelectProxy(ctx, probeGroup, target); err != nil {
		return nil, fmt.Errorf(i18n.T("切换探测节点「%s」失败：%v"), target, err)
	}
	return s.d.httpVia(port, timeout), nil
}

// measureExit finds the exit endpoint of target: the user's own public
// endpoint for the direct connection, else the locator's probe through
// the node (serialized by the locator, cached 24 h for exits.go; here it
// is always measured anew by the probe itself).
func (s *Service) measureExit(ctx context.Context, target string) (model.ExitInfo, error) {
	if target == model.ProbeDirect {
		ep, err := s.d.loc.Direct(ctx)
		if err != nil {
			return model.ExitInfo{}, err
		}
		info := model.ExitInfo{Node: target, Source: model.LocateProbe, Exit: ep, MeasuredAt: s.d.now()}
		if ep.Place != nil {
			p := *ep.Place
			info.Place = &p
		}
		return info, nil
	}
	s.mu.Lock()
	port := s.state.probePort
	s.mu.Unlock()
	if port == 0 {
		return model.ExitInfo{}, errProbePort
	}
	sel := func(ctx context.Context, n string) error { return s.d.ctrl.SelectProxy(ctx, probeGroup, n) }
	info, err := s.d.loc.Probe(ctx, sel, port, target)
	if err != nil {
		return model.ExitInfo{}, err
	}
	info.Node = target
	s.storeExit(info) // the exit map benefits too
	return info, nil
}

// checkTarget validates a probe target against the running core.
func (s *Service) checkTarget(target string) error {
	s.mu.Lock()
	running := s.state.st.Core == model.CoreRunning
	snap := s.state.proxies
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
	if p, ok := snap.Proxies[target]; !ok {
		return fmt.Errorf(i18n.T("找不到节点「%s」"), target)
	} else if _, isGroup := groupTypes[p.Type]; isGroup {
		return fmt.Errorf(i18n.T("「%s」是代理组，请选择具体节点"), target)
	}
	return nil
}

// ---- IP 纯净度 ----

// ProbeIP measures target's exit in the background: the trace and the
// local databases always; with online also ip-api.com and ippure.com
// through the same exit. Progress and the result land in Probe().IP
// (TopicProbe).
func (s *Service) ProbeIP(target string, online bool) error {
	if err := s.checkTarget(target); err != nil {
		return err
	}
	s.mu.Lock()
	if s.state.probe.ip == nil {
		s.state.probe.ip = map[string]model.IPReport{}
	}
	if cur, ok := s.state.probe.ip[target]; ok && cur.Running {
		s.mu.Unlock()
		return errProbeBusy
	}
	s.state.probe.ip[target] = model.IPReport{Target: target, Running: true}
	s.mu.Unlock()
	s.em.emit(TopicProbe)
	s.goBackground(func() { s.probeIP(target, online) })
	return nil
}

func (s *Service) probeIP(target string, online bool) {
	ctx, cancel := s.svcCtx(probeIPTimeout)
	defer cancel()
	if !s.lockProbeExit(ctx) {
		s.mu.Lock()
		s.state.probe.ip[target] = model.IPReport{Target: target, Error: errProbeGroupBusy.Error(), CheckedAt: s.d.now()}
		s.mu.Unlock()
		s.em.emit(TopicProbe)
		return
	}
	defer s.probeExitMu.Unlock()

	rep := model.IPReport{Target: target}
	info, err := s.measureExit(ctx, target)
	if err != nil {
		rep.Error = err.Error()
	} else {
		rep = ipReportFrom(target, info)
		if online {
			client, cerr := s.exitClient(ctx, target, probeOnlineTimeout)
			if cerr != nil {
				rep.RiskError = cerr.Error()
			} else {
				rep.Risk, rep.RiskError = fetchRisk(ctx, client)
				for _, r := range rep.Risk {
					rep.SourceNames = append(rep.SourceNames, r.Source)
				}
				applyRisk(&rep)
			}
		}
	}
	rep.CheckedAt = s.d.now()
	s.mu.Lock()
	s.state.probe.ip[target] = rep
	s.mu.Unlock()
	s.em.emit(TopicProbe)
}

// ipReportFrom builds the offline part of a report from a measured exit.
func ipReportFrom(target string, info model.ExitInfo) model.IPReport {
	rep := model.IPReport{Target: target, IP: info.Exit.IP, ASN: info.Exit.ASN, Org: info.Exit.ISP, Colo: info.Colo, SourceNames: []string{srcTrace}}
	if info.Place != nil {
		p := *info.Place
		rep.Place = &p
	}
	if info.Exit.Place != nil {
		rep.DBCountry = info.Exit.Place.Country
	}
	if rep.ASN != "" || rep.Org != "" || rep.DBCountry != "" {
		rep.SourceNames = append(rep.SourceNames, srcGeoDB)
	}
	rep.Kind = locate.Kind(rep.ASN, rep.Org)
	// Native vs broadcast, offline: the database's country for the block
	// against where Cloudflare saw the request come from. Weak but free.
	geoCC := ""
	if rep.Place != nil {
		geoCC = rep.Place.Country
	}
	switch {
	case rep.DBCountry == "" || geoCC == "":
		rep.Native = model.NativeUnknown
	case strings.EqualFold(rep.DBCountry, geoCC):
		rep.Native = model.NativeYes
		rep.NativeWhy = i18n.Tf("数据库归属 %s，Cloudflare 判定 %s，一致（本地推断）", geo.CountryName(rep.DBCountry), geo.CountryName(geoCC))
	default:
		rep.Native = model.NativeBroadcast
		rep.NativeWhy = i18n.Tf("数据库归属 %s，Cloudflare 判定 %s，不一致（本地推断）", geo.CountryName(rep.DBCountry), geo.CountryName(geoCC))
	}
	return rep
}

// applyRisk lets the online sources refine the kind and the native verdict.
func applyRisk(rep *model.IPReport) {
	for _, r := range rep.Risk {
		if r.HasFlags {
			switch {
			case r.Mobile:
				rep.Kind = model.IPKindMobile
			case r.Hosting:
				rep.Kind = model.IPKindDatacenter
			case rep.Kind == model.IPKindUnknown:
				rep.Kind = model.IPKindResidential
			}
		}
		if r.HasScore && r.Residential {
			rep.Kind = model.IPKindResidential
		}
		if r.HasBroadcast {
			if r.Broadcast {
				rep.Native = model.NativeBroadcast
			} else {
				rep.Native = model.NativeYes
			}
			rep.NativeWhy = i18n.Tf("%s 判定", r.Source)
		}
	}
}

// fetchRisk asks both free sources concurrently through client; each that
// answers adds a RiskInfo, the failures are joined into err text.
func fetchRisk(ctx context.Context, client *http.Client) ([]model.RiskInfo, string) {
	type res struct {
		r   model.RiskInfo
		err error
	}
	ch := make(chan res, 1)
	go func() {
		r, err := fetchIppure(ctx, client, ippureURL)
		ch <- res{r, err}
	}()
	r1, err1 := fetchIPAPI(ctx, client, ipAPIURL)
	r2 := <-ch
	var out []model.RiskInfo
	var errs []string
	if err1 != nil {
		errs = append(errs, srcIPAPI+": "+err1.Error())
	} else {
		out = append(out, r1)
	}
	if r2.err != nil {
		errs = append(errs, srcIppure+": "+r2.err.Error())
	} else {
		out = append(out, r2.r)
	}
	return out, strings.Join(errs, "; ")
}

func getJSON(ctx context.Context, client *http.Client, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Lanflow/0.1 ip-check")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// fetchIPAPI reads ip-api.com's free JSON endpoint (no key, HTTP only,
// 45 requests a minute): the proxy / hosting / mobile flags.
func fetchIPAPI(ctx context.Context, client *http.Client, url string) (model.RiskInfo, error) {
	var v struct {
		Status      string `json:"status"`
		Message     string `json:"message"`
		CountryCode string `json:"countryCode"`
		Mobile      bool   `json:"mobile"`
		Proxy       bool   `json:"proxy"`
		Hosting     bool   `json:"hosting"`
	}
	if err := getJSON(ctx, client, url, &v); err != nil {
		return model.RiskInfo{}, err
	}
	if v.Status != "success" {
		if v.Message == "" {
			v.Message = "status " + v.Status
		}
		return model.RiskInfo{}, errors.New(v.Message)
	}
	return model.RiskInfo{Source: srcIPAPI, HasFlags: true, Proxy: v.Proxy, Hosting: v.Hosting, Mobile: v.Mobile, RegionOfBlock: strings.ToUpper(v.CountryCode)}, nil
}

// fetchIppure reads ippure.com's public info endpoint (no key): fraud
// score, residential and broadcast verdicts.
func fetchIppure(ctx context.Context, client *http.Client, url string) (model.RiskInfo, error) {
	var v struct {
		IP            string          `json:"ip"`
		CountryCode   string          `json:"countryCode"`
		FraudScore    json.Number     `json:"fraudScore"`
		IsResidential bool            `json:"isResidential"`
		IsBroadcast   json.RawMessage `json:"isBroadcast"`
	}
	if err := getJSON(ctx, client, url, &v); err != nil {
		return model.RiskInfo{}, err
	}
	if v.IP == "" {
		return model.RiskInfo{}, errors.New(i18n.T("响应中没有 ip 字段"))
	}
	r := model.RiskInfo{Source: srcIppure, HasScore: true, Residential: v.IsResidential, RegionOfBlock: strings.ToUpper(v.CountryCode)}
	if f, err := v.FraudScore.Float64(); err == nil {
		r.Score = int(f)
	}
	if len(v.IsBroadcast) > 0 && string(v.IsBroadcast) != "null" {
		r.HasBroadcast = true
		r.Broadcast = string(v.IsBroadcast) == "true"
	}
	return r, nil
}

// ---- 解锁检测 ----

// ProbeUnlock runs the unlock table through target in the background;
// results arrive one by one in Probe().Unlock[target] (TopicProbe).
func (s *Service) ProbeUnlock(target string) error {
	if err := s.checkTarget(target); err != nil {
		return err
	}
	s.mu.Lock()
	if s.state.probe.unlock == nil {
		s.state.probe.unlock = map[string]model.UnlockReport{}
	}
	if cur, ok := s.state.probe.unlock[target]; ok && cur.Running {
		s.mu.Unlock()
		return errProbeBusy
	}
	rep := model.UnlockReport{Target: target, Running: true, Results: make([]model.UnlockResult, len(unlockChecks))}
	for i, ck := range unlockChecks {
		rep.Results[i] = model.UnlockResult{Service: ck.Name, Status: model.UnlockPending}
	}
	s.state.probe.unlock[target] = rep
	s.mu.Unlock()
	s.em.emit(TopicProbe)
	s.goBackground(func() { s.probeUnlock(target) })
	return nil
}

func (s *Service) probeUnlock(target string) {
	ctx, cancel := s.svcCtx(probeUnlockTimeout)
	defer cancel()
	if !s.lockProbeExit(ctx) {
		s.mu.Lock()
		rep := s.state.probe.unlock[target]
		rep.Running = false
		rep.CheckedAt = s.d.now()
		rep.Error = errProbeGroupBusy.Error()
		s.state.probe.unlock[target] = rep
		s.mu.Unlock()
		s.em.emit(TopicProbe)
		return
	}
	defer s.probeExitMu.Unlock()

	client, err := s.exitClient(ctx, target, unlockTimeout)
	var results []model.UnlockResult
	if err == nil {
		results = runUnlockChecks(ctx, client, unlockChecks, func(i int, r model.UnlockResult) {
			s.mu.Lock()
			rep := s.state.probe.unlock[target]
			if i < len(rep.Results) {
				rep.Results[i] = r
				rep.Done++
			}
			s.state.probe.unlock[target] = rep
			s.mu.Unlock()
			s.em.emit(TopicProbe)
		})
	}
	s.mu.Lock()
	rep := s.state.probe.unlock[target]
	rep.Running = false
	rep.CheckedAt = s.d.now()
	if err != nil {
		rep.Error = err.Error()
	} else {
		rep.Results = results
		rep.Done = len(results)
	}
	s.state.probe.unlock[target] = rep
	s.mu.Unlock()
	s.em.emit(TopicProbe)
}
