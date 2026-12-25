package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/profile"
)

const (
	node = "东京 03"
	ipA  = "45.76.211.38"
	ipB  = "104.28.157.42"

	hostCF     = "www.cloudflare.com"
	hostIpify  = "api.ipify.org"
	hostQuery  = "api.ipquery.io"
	hostIPPure = "my.ippure.com"
)

// The sources, answering well about ipA.
func traceOK(string) string { return "fl=1\nip=" + ipA + "\nloc=JP\ncolo=NRT\n" }
func ipifyOK(string) string { return `{"ip":"` + ipA + `"}` }
func queryOK(string) string {
	return `{"ip":"` + ipA + `","location":{"country_code":"JP"},"risk":{"is_mobile":false,"is_vpn":true,"is_tor":false,"is_proxy":false,"is_datacenter":true,"risk_score":0}}`
}
func ippureOK(string) string {
	return `{"ip":"` + ipA + `","countryCode":"JP","fraudScore":42,"isResidential":false,"isBroadcast":true}`
}

// sites plays the sources and every other site (the services: 403) for one
// client, and records what was asked.
type sites struct {
	mu   sync.Mutex
	seen []string // hosts, in order
	// answers by host: the body, or "" with a status or an error from fail.
	ok   map[string]func(path string) string
	fail map[string]any // int = HTTP status, error = the request fails
	head http.Header    // of every failed answer
	// answer, when set, is asked first; "" leaves the answer to the maps.
	answer func(r *http.Request) string
	// hold, when set, is called for every request before its answer.
	hold func(r *http.Request)
	// stubborn: requests are answered although they were canceled.
	stubborn bool
}

func newSites() *sites {
	return &sites{
		ok:   map[string]func(string) string{hostCF: traceOK, hostIpify: ipifyOK, hostQuery: queryOK, hostIPPure: ippureOK},
		fail: map[string]any{},
	}
}

func (s *sites) RoundTrip(r *http.Request) (*http.Response, error) {
	host := r.URL.Host
	s.mu.Lock()
	s.seen = append(s.seen, host)
	hold, stubborn, fail, ok, head := s.hold, s.stubborn, s.fail[host], s.ok[host], s.head
	answer := s.answer
	s.mu.Unlock()
	if hold != nil {
		hold(r)
	}
	if err := r.Context().Err(); err != nil && !stubborn {
		return nil, err
	}
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}
	body := ""
	switch f := fail.(type) {
	case error:
		return nil, f
	case int:
		resp.StatusCode = f
		if head != nil {
			resp.Header = head.Clone()
		}
	default:
		if answer != nil {
			body = answer(r)
		}
		if body != "" {
			break
		}
		if ok != nil {
			body = ok(r.URL.Path)
		} else {
			resp.StatusCode = http.StatusForbidden
		}
	}
	resp.Body, resp.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
	return resp, nil
}

func (s *sites) set(fn func(s *sites)) { s.mu.Lock(); fn(s); s.mu.Unlock() }

// asked returns the requests to the hosts since the last call with clear.
func (s *sites) asked(clear bool, hosts ...string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, h := range s.seen {
		if len(hosts) == 0 || slices.Contains(hosts, h) {
			out = append(out, h)
		}
	}
	if clear {
		s.seen = nil
	}
	return out
}

func (s *sites) client() *http.Client { return &http.Client{Transport: s} }

var addressHosts = []string{hostCF, hostIpify, hostQuery, hostIPPure}

// sourcesOnly is a settings file with the lists, more services and history
// turned off, for the tests that turn on what they look at.
const sourcesOnly = `{"Probe": {"NetworkLists": false, "AppleRelay": false, "SpamhausDROP": false, "MoreServices": false, "History": false}}`

// probeHarness is a harness whose exits all lead to st: the probe listener's
// client only; any other client fails, and the leak check stays on the
// machine. Its settings are sourcesOnly.
func probeHarness(t *testing.T, st *sites) *harness {
	t.Helper()
	return probeHarnessFrom(t, st, sourcesOnly)
}

// probeHarnessFrom is probeHarness with the given settings file; "" for a
// fresh installation.
func probeHarnessFrom(t *testing.T, st *sites, settings string) *harness {
	t.Helper()
	h := newHarness(t, func(h *harness) {
		if settings == "" {
			return
		}
		if err := os.WriteFile(filepath.Join(h.dir, settingsFile), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	h.s.d.httpVia = func(port int, _ time.Duration) *http.Client {
		if port == 40000 {
			return st.client()
		}
		return failingClient()
	}
	h.s.d.httpDirect = func(time.Duration) *http.Client { return failingClient() }
	h.s.d.httpDirect6 = func(time.Duration) *http.Client { return failingClient() }
	h.s.d.appDNS = func(context.Context, string, string, string) ([]string, error) { return []string{"198.18.0.7"}, nil }
	h.s.d.stun = func(context.Context) (string, error) { return "", netx.ErrSTUNUnreachable }
	h.loc.known = map[string]model.EndpointInfo{
		ipA: {ASN: "AS20473", ISP: "Vultr", Place: &model.Place{Country: "US", City: "美国"}},
	}
	return h
}

func startCore(t *testing.T, h *harness) {
	t.Helper()
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	stopMainProbe(h)
}

// waitProbe polls until cond holds on the probe state (background work).
func waitProbe(t *testing.T, s *Service, cond func(model.ProbeState) bool) model.ProbeState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if p := s.Probe(); cond(p) {
			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("probe state never satisfied: %+v", s.Probe())
	return model.ProbeState{}
}

// waitRuns waits until no run is live and the probe group is free, so that
// everything a run does is done.
func waitRuns(t *testing.T, h *harness) model.ProbeState {
	t.Helper()
	if !waitFor(func() bool {
		h.s.mu.Lock()
		defer h.s.mu.Unlock()
		return len(h.s.state.probe.runs) == 0
	}) {
		t.Fatalf("a run is still live: %+v", h.s.Probe())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !h.s.lockProbeExit(ctx) {
		t.Fatal("probeExitMu was not released")
	}
	h.s.probeExitMu.Unlock()
	return h.s.Probe()
}

func probeAll(t *testing.T, h *harness, target string) (model.IPReport, model.UnlockReport) {
	t.Helper()
	if err := h.s.ProbeAll(target, ""); err != nil {
		t.Fatal(err)
	}
	p := waitRuns(t, h)
	if p.Run.Running || p.IP[target].Running || p.Unlock[target].Running {
		t.Fatalf("still running: %+v", p)
	}
	return p.IP[target], p.Unlock[target]
}

func factOf(rep model.IPReport, source string) model.SourceFact {
	for _, f := range rep.Sources {
		if f.Source == source {
			return f
		}
	}
	return model.SourceFact{}
}

// mainIP is the primary address of rep, "" without one.
func mainIP(rep model.IPReport) string {
	if len(rep.Addresses) == 0 {
		return ""
	}
	return rep.Addresses[0].IP
}

// One run fills the three groups through one selection of the node; the
// conclusions follow what the sources said of the address.
func TestProbeAll(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	if err := h.s.ProbeAll(node, ""); err == nil {
		t.Fatal("must need the running core")
	}
	startCore(t, h)
	if err := h.s.ProbeAll("", ""); err == nil {
		t.Fatal("empty target must be refused")
	}
	if err := h.s.ProbeAll("节点选择", ""); err == nil || !strings.Contains(err.Error(), "代理组") {
		t.Fatalf("group target: %v", err)
	}
	rep, unlock := probeAll(t, h, node)
	if rep.Error != "" || len(rep.Addresses) != 1 || rep.CheckedAt.IsZero() {
		t.Fatalf("report = %+v", rep)
	}
	if a := rep.Addresses[0]; a.IP != ipA || a.Kind != model.IPKindDatacenter || a.Region != model.RegionDiffer || len(a.SeenBy) != 3 || a.Local.ASN != "AS20473" || a.PlaceFrom != model.SourceCloudflare {
		t.Errorf("address = %+v", a)
	}
	if a := rep.Addresses[0]; a.Place == nil || a.Place.Country != "JP" || a.Local.Place == nil || a.Local.Place.Country != "US" || a.Local.ISP != "Vultr" || factOf(rep, model.SourceCloudflare).Colo != "NRT" {
		t.Errorf("place = %+v", a)
	}
	yes := func(b *bool) bool { return b != nil && *b }
	if f := factOf(rep, model.SourceIPQuery); f.Score == nil || *f.Score != 0 || f.RecentOK != 1 || f.RecentTotal != 1 || !yes(f.Datacenter) || !(yes(f.Proxy) || yes(f.VPN)) {
		t.Errorf("IPQuery fact = %+v", f)
	}
	if f := factOf(rep, model.SourceIPPure); f.Score == nil || *f.Score != 42 || !yes(f.Broadcast) {
		t.Errorf("IPPure fact = %+v", f)
	}
	if unlock.Done != len(unlockChecks) || len(unlock.Results) != len(unlockChecks) || unlock.Error != "" || unlock.CheckedAt.IsZero() {
		t.Errorf("unlock = %+v", unlock)
	}
	if lk := h.s.LeakCheck(); lk.Checking || len(lk.Items) != 5 {
		t.Errorf("leak = %+v", lk)
	}
	if got := st.asked(false, addressHosts...); len(got) != 3 {
		t.Errorf("address requests = %q, want one per source and no ipify", got)
	}
	h.ctrl.mu.Lock()
	var selected int
	for _, sel := range h.ctrl.selected {
		if sel[0] == probeGroup {
			selected++
			if sel[1] != node {
				t.Errorf("selected %q", sel[1])
			}
		}
	}
	h.ctrl.mu.Unlock()
	if selected != 1 {
		t.Errorf("the node was selected %d times, want once for the run", selected)
	}
	h.s.mu.Lock()
	exit := h.s.state.exits[node]
	h.s.mu.Unlock()
	if exit.Exit.IP != ipA || exit.Source != model.LocateProbe {
		t.Errorf("exit cache = %+v", exit)
	}
}

// Every reader gets copies, and nothing a reader does reaches the state.
func TestProbeStateCopied(t *testing.T) {
	h := probeHarness(t, newSites())
	startCore(t, h)
	rep, _ := probeAll(t, h, node)
	rep.Sources[0].Source, rep.Addresses[0].IP = "x", "x"
	rep = h.s.Probe().IP[node]
	if rep.Sources[0].Source == "x" || rep.Addresses[0].IP == "x" {
		t.Fatalf("shared with a reader: %+v", rep)
	}
}

// Cloudflare does not answer: ipify gives the address over the same path,
// without a data centre.
func TestProbeAllFallback(t *testing.T) {
	st := newSites()
	st.fail[hostCF] = timeoutErr{}
	h := probeHarness(t, st)
	clients := 0
	via := h.s.d.httpVia
	h.s.d.httpVia = func(port int, d time.Duration) *http.Client {
		if port == 40000 {
			clients++ // one goroutine, the run's
		}
		return via(port, d)
	}
	startCore(t, h)
	rep, unlock := probeAll(t, h, node)
	if rep.Error != "" || mainIP(rep) != ipA || factOf(rep, model.SourceIpify).Colo != "" || len(rep.Addresses) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if cf, ip := factOf(rep, model.SourceCloudflare), factOf(rep, model.SourceIpify); cf.Status != model.SourceTimeout || ip.Status != model.SourceOK || rep.Sources[1].Source != model.SourceIpify {
		t.Errorf("sources = %+v", rep.Sources)
	}
	if clients != 1 {
		t.Errorf("%d clients were made for the run, want one", clients)
	}
	if unlock.Done != len(unlockChecks) {
		t.Errorf("unlock = %+v", unlock)
	}
	// No trace, so nothing new for the exit cache.
	if len(h.loc.recorded) != 0 {
		t.Errorf("recorded %q", h.loc.recorded)
	}
}

// At most five requests about the address; only a timeout or a 5xx is
// repeated, once for both risk sources together.
func TestProbeAllBudget(t *testing.T) {
	for _, c := range []struct {
		name string
		cf   any
		risk any
		want int
	}{
		{"503", nil, 503, 4},
		{"503, no trace", 503, 503, 5},
		{"timeout, no trace", timeoutErr{}, timeoutErr{}, 5},
		{"429", nil, 429, 3},
		{"403", nil, 403, 3},
		{"401", nil, 401, 3},
		{"404", nil, 404, 3},
		{"redirect", nil, 302, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			if c.cf != nil {
				st.fail[hostCF] = c.cf
			}
			st.fail[hostQuery], st.fail[hostIPPure] = c.risk, c.risk
			h := probeHarness(t, st)
			startCore(t, h)
			rep, _ := probeAll(t, h, node)
			if got := st.asked(false, addressHosts...); len(got) != c.want {
				t.Errorf("requests = %q, want %d", got, c.want)
			}
			if mainIP(rep) != ipA || rep.Error != "" || factOf(rep, model.SourceIPQuery).Status == model.SourceOK || factOf(rep, model.SourceIPPure).Status == model.SourceOK {
				t.Errorf("report = %+v", rep)
			}
		})
	}
	// An answer that is no JSON is not asked for again either.
	st := newSites()
	st.ok[hostQuery] = func(string) string { return "<html>" }
	h := probeHarness(t, st)
	startCore(t, h)
	if rep, _ := probeAll(t, h, node); factOf(rep, model.SourceIPQuery).Status != model.SourceInvalid || len(st.asked(false, hostQuery)) != 1 {
		t.Errorf("invalid answer: %+v, asked %q", rep.Sources, st.asked(false))
	}
}

// A redirect is followed to the same host over HTTPS only.
func TestFetchSourceRedirects(t *testing.T) {
	h := probeHarness(t, newSites())
	for to, want := range map[string]int{
		"https://api.example.com/two": 200, "http://api.example.com/two": 302, "https://other.example.com/": 302,
		"https://api.example.com:444/": 302, "https://api.example.com/loop": 302,
	} {
		var hosts []string
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Scheme+"://"+r.URL.Host)
			resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}
			if r.URL.Path == "/one" || r.URL.Path == "/loop" {
				resp.StatusCode = http.StatusFound
				resp.Header.Set("Location", to)
			}
			return resp, nil
		})}
		if resp := h.s.fetchSource(context.Background(), client, "https://api.example.com/one", "", time.Second); resp.Code != want || resp.Err != nil {
			t.Errorf("%s: %d %v, want %d", to, resp.Code, resp.Err, want)
		}
		if slices.ContainsFunc(hosts, func(h string) bool { return h != "https://api.example.com" }) || len(hosts) > 1+maxSameHostRedirects {
			t.Errorf("%s: asked %q", to, hosts)
		}
	}
}

// The direct exit's address, risk and services all go through the client
// bound to the physical interface; without one nothing is asked.
func TestProbeAllDirectBound(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st) // httpDirect, the unbound client, fails
	made := 0
	h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) { made++; return st.client(), nil }
	rep, unlock := probeAll(t, h, model.ProbeDirect) // the core is not needed
	if mainIP(rep) != ipA || factOf(rep, model.SourceIPQuery).Status != model.SourceOK || factOf(rep, model.SourceIPPure).Status != model.SourceOK || unlock.Done != len(unlockChecks) || made != 1 {
		t.Fatalf("report = %+v\nunlock = %+v\nclients: %d", rep, unlock, made)
	}
	for _, r := range unlock.Results {
		if r.Status == model.UnlockError {
			t.Errorf("%s went elsewhere: %+v", r.Service, r)
		}
	}
	if len(h.s.LeakCheck().Items) != 0 {
		t.Error("the leak check ran without the core")
	}
	if len(h.loc.recorded) != 0 {
		t.Errorf("the direct exit went into the exit cache: %q", h.loc.recorded)
	}

	st.asked(true)
	h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) {
		return nil, errors.New("no physical interface")
	}
	rep, unlock = probeAll(t, h, model.ProbeDirect)
	if rep.Error != "no physical interface" || unlock.Error != rep.Error || len(rep.Addresses) != 0 {
		t.Errorf("report = %+v\nunlock = %+v", rep, unlock)
	}
	for _, f := range rep.Sources {
		if f.Status != model.SourceSkipped {
			t.Errorf("%s = %q", f.Source, f.Status)
		}
	}
	if got := st.asked(false); len(got) != 0 {
		t.Errorf("requests without an interface: %q", got)
	}
}

// On iOS the VPN can come up during a direct run: what was measured is then
// taken back, also from a run that was stopped.
func TestProbeDirectLostOnPhone(t *testing.T) {
	saved := onPhone
	t.Cleanup(func() { onPhone = saved })
	onPhone = func() bool { return true }
	for _, stop := range []bool{false, true} {
		st := newSites()
		h := probeHarness(t, st)
		var mu sync.Mutex
		up := false
		h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) {
			mu.Lock()
			defer mu.Unlock()
			if up {
				return nil, errTunnelDirect
			}
			return st.client(), nil
		}
		reached, goOn := make(chan struct{}), make(chan struct{})
		var once sync.Once
		st.hold = func(r *http.Request) {
			if !slices.Contains(addressHosts, r.URL.Host) {
				once.Do(func() { close(reached) })
				select {
				case <-goOn:
				case <-r.Context().Done():
				}
			}
		}
		if err := h.s.ProbeAll(model.ProbeDirect, ""); err != nil {
			t.Fatal(err)
		}
		<-reached // the address is there, the services are out
		if rep := h.s.Probe().IP[model.ProbeDirect]; mainIP(rep) != ipA {
			t.Fatalf("before: %+v", rep)
		}
		mu.Lock()
		up = true
		mu.Unlock()
		if stop {
			_ = h.s.StopProbe()
		}
		close(goOn)
		p := waitRuns(t, h)
		rep, unlock := p.IP[model.ProbeDirect], p.Unlock[model.ProbeDirect]
		if rep.Error != errTunnelDirect.Error() || len(rep.Addresses) != 0 || unlock.Error != rep.Error || rep.Running || unlock.Running || rep.Round == 0 || unlock.Round != rep.Round {
			t.Errorf("stopped %v: report = %+v\nunlock = %+v", stop, rep, unlock)
		}
		if a := h.s.state.probe.addrs[model.ProbeDirect]; a != nil { // no run is left
			t.Errorf("stopped %v: other exits are still compared with %q", stop, a)
		}
	}
}

// holdSites makes every request wait until release or its cancellation; a
// stubborn one waits for release alone and is then answered.
func holdSites(st *sites, stubborn bool) (started <-chan struct{}, release func()) {
	first, open := make(chan struct{}), make(chan struct{})
	var once, closing sync.Once
	st.set(func(st *sites) {
		st.stubborn = stubborn
		st.hold = func(r *http.Request) {
			once.Do(func() { close(first) })
			canceled := r.Context().Done()
			if stubborn {
				canceled = nil
			}
			select {
			case <-open:
			case <-canceled:
			}
		}
	})
	return first, func() { closing.Do(func() { close(open) }) }
}

func TestProbeAllStop(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	if err := h.s.StopProbe(); err != nil {
		t.Fatalf("nothing to stop: %v", err)
	}
	startCore(t, h)
	if err := h.s.RunLeakCheck(); err != nil {
		t.Fatal(err)
	}
	before := h.s.LeakCheck()
	hung := make(chan struct{})
	h.s.d.stun = func(ctx context.Context) (string, error) { <-ctx.Done(); close(hung); return "", ctx.Err() }

	started, release := holdSites(st, false)
	defer release()
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	if r := h.s.Probe().Run; !r.Running || r.Target != node {
		t.Fatalf("run = %+v", r)
	}
	if err := h.s.ProbeAll("香港 01", ""); !errors.Is(err, errProbeRunning) {
		t.Fatalf("a second run: %v", err)
	}
	if err := h.s.ProbeIP(node, false); !errors.Is(err, errProbeBusy) {
		t.Fatalf("a part of the run again: %v", err)
	}
	<-started
	if !waitFor(func() bool { return h.s.LeakCheck().Checking }) {
		t.Fatal("no leak check")
	}
	if err := h.s.StopProbe(); err != nil {
		t.Fatal(err)
	}
	p := h.s.Probe() // at once, without waiting
	rep, unlock := p.IP[node], p.Unlock[node]
	if p.Run.Running || rep.Running || unlock.Running || rep.Error == "" {
		t.Fatalf("after the stop: %+v", p)
	}
	for _, f := range rep.Sources {
		if f.Status != model.SourceCanceled {
			t.Errorf("%s = %q", f.Source, f.Status)
		}
	}
	for _, r := range unlock.Results {
		if r.Status != model.UnlockError || r.Note != "已停止" {
			t.Errorf("%+v", r)
		}
	}
	if lk := h.s.LeakCheck(); lk.Checking || !lk.CheckedAt.Equal(before.CheckedAt) || len(lk.Items) != len(before.Items) {
		t.Errorf("leak check = %+v, want the earlier one", lk)
	}
	<-hung
	waitRuns(t, h) // the lock is free
	if ok, total := h.s.pauses.Recent(model.SourceCloudflare); total != 0 {
		t.Errorf("the stopped request counts: %d of %d", ok, total)
	}

	// The first run's answer arrives after a stop and changes nothing, not
	// even the run that has started since.
	started, release = holdSites(st, true)
	h.s.d.stun = func(context.Context) (string, error) { return "", netx.ErrSTUNUnreachable }
	st.set(func(st *sites) { st.ok[hostCF] = func(string) string { return "ip=" + ipB + "\nloc=US\ncolo=LAX\n" } })
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.s.StopProbe(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatalf("a run right after the stop: %v", err)
	}
	h.loc.mu.Lock()
	recorded := len(h.loc.recorded)
	h.loc.mu.Unlock()
	st.asked(true)
	st.set(func(st *sites) { st.hold, st.stubborn, st.ok[hostCF] = nil, false, traceOK })
	release()
	p = waitRuns(t, h)
	if rep := p.IP[node]; mainIP(rep) != ipA || rep.Error != "" || len(rep.Addresses) != 1 {
		t.Errorf("the new run = %+v", rep)
	}
	h.loc.mu.Lock()
	recorded = len(h.loc.recorded) - recorded
	h.loc.mu.Unlock()
	if recorded != 1 {
		t.Errorf("%d results went into the exit cache, want the new run's only", recorded)
	}
	if got := st.asked(false, hostCF, hostQuery); len(got) != 2 {
		t.Errorf("asked after the release: %q; the stopped run went on", got)
	}
}

// A run that ends while its path is being chosen says what ended it: the
// canceled choice is not a failure of the exit.
func TestProbeEndWhileChoosingPath(t *testing.T) {
	for _, target := range []string{node, model.ProbeDirect} {
		for _, c := range []struct {
			name string
			end  func(s *Service)
			note string
		}{
			{"stop", func(s *Service) { _ = s.StopProbe() }, "已停止"},
			{"change", func(s *Service) { s.endProbeRuns() }, "网络或设置已变化，请重新检测"},
			{"network", func(s *Service) { s.endProbeRunsFor(endedByNetwork) }, "网络已变化，请重新检测"},
		} {
			t.Run(target+"/"+c.name, func(t *testing.T) {
				h := probeHarness(t, newSites())
				choosing := make(chan struct{})
				h.s.d.directProbe = func(ctx context.Context, _ time.Duration) (*http.Client, error) {
					close(choosing)
					<-ctx.Done()
					return nil, ctx.Err()
				}
				startCore(t, h)
				h.ctrl.hook(func(f *fakeCtrl) {
					f.selectFn = func(ctx context.Context, group string) error {
						if group != probeGroup {
							return nil
						}
						close(choosing)
						<-ctx.Done()
						return ctx.Err()
					}
				})
				if err := h.s.ProbeAll(target, ""); err != nil {
					t.Fatal(err)
				}
				<-choosing
				c.end(h.s)
				p := waitRuns(t, h)
				rep, unlock := p.IP[target], p.Unlock[target]
				if rep.Error != c.note || unlock.Error != "" || rep.Running || unlock.Running {
					t.Errorf("errors = %q, %q", rep.Error, unlock.Error)
				}
				for _, f := range rep.Sources {
					if f.Status != model.SourceCanceled || (f.Detail == c.note) != (c.name != "stop") {
						t.Errorf("%s = %q, %q", f.Source, f.Status, f.Detail)
					}
				}
				for _, r := range unlock.Results {
					if r.Status != model.UnlockError || r.Note != c.note {
						t.Errorf("%+v", r)
					}
				}
			})
		}
	}
}

// What was found before the stop stays.
func TestProbeStopKeepsResults(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	startCore(t, h)
	reached := make(chan struct{}, 1)
	st.hold = func(r *http.Request) {
		if r.URL.Host == hostIPPure {
			reached <- struct{}{}
			<-r.Context().Done()
		}
	}
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	<-reached
	waitProbe(t, h.s, func(p model.ProbeState) bool { return factOf(p.IP[node], model.SourceIPQuery).Status == model.SourceOK })
	_ = h.s.StopProbe()
	p := waitRuns(t, h)
	rep := p.IP[node]
	if mainIP(rep) != ipA || rep.Error != "" || rep.LastKnown != nil || factOf(rep, model.SourceIPQuery).Status != model.SourceOK || factOf(rep, model.SourceIPPure).Status != model.SourceCanceled {
		t.Errorf("report = %+v", rep)
	}
	if !slices.Equal(rep.Addresses[0].SeenBy, []string{model.SourceCloudflare, model.SourceIPQuery}) {
		t.Errorf("address = %+v", rep.Addresses[0])
	}
}

// Everything that may move the exit ends the run at once and is what the run
// says of itself; Lanflow's own DNS change does not.
func TestProbeEndsOnChange(t *testing.T) {
	why := map[string]ending{
		"stop": endedByStop, "restart": endedByReload, "start while running": endedByReload, "crash": endedByStop, "external stop": endedByStop,
		"another core": endedByReload, "hot reload": endedByReload, "mode": endedByChange, "mode in the settings": endedByChange,
		"network": endedByNetwork, "close all connections": endedByCut, "wake": endedByNetwork,
	}
	for _, c := range []struct {
		name string
		do   func(t *testing.T, n *netHarness)
		live bool
	}{
		{"stop", func(t *testing.T, n *netHarness) { _ = n.s.StopCore() }, false},
		{"restart", func(t *testing.T, n *netHarness) { _ = n.s.RestartCore() }, false},
		{"start while running", func(t *testing.T, n *netHarness) { _ = n.s.StartCore() }, false},
		{"crash", func(t *testing.T, n *netHarness) {
			setMgrRunning(n.harness, false)
			n.s.handleCrash(errors.New("exit status 2"))
		}, false},
		{"external stop", func(t *testing.T, n *netHarness) {
			n.s.opMu.Lock()
			defer n.s.opMu.Unlock()
			n.s.handleExternalStopLocked(core.ErrUserStop)
		}, false},
		{"another core", func(t *testing.T, n *netHarness) {
			bin := filepath.Join(n.dir, "mihomo-other")
			if err := n.s.switchCore(bin, bin, "", true); err != nil {
				t.Log(err) // the old core was stopped all the same
			}
		}, false},
		{"hot reload", func(t *testing.T, n *netHarness) {
			n.s.opMu.Lock()
			defer n.s.opMu.Unlock()
			if err := n.s.reloadLocked(); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"mode", func(t *testing.T, n *netHarness) { _ = n.s.SetMode(model.ModeGlobal) }, false},
		{"the same mode", func(t *testing.T, n *netHarness) { _ = n.s.SetMode(n.s.Status().Mode) }, true},
		{"mode in the settings", func(t *testing.T, n *netHarness) {
			set := n.s.Settings()
			set.Mode = model.ModeGlobal
			if err := n.s.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"network", func(t *testing.T, n *netHarness) {
			n.set(func(n *netHarness) { n.info.Gateway, n.ifaces = "10.0.0.1", map[string]string{"en0": "10.0.0.7/24"} })
			n.s.NetworkChanged()
			n.s.runPendingRecheck()
		}, false},
		{"close all connections", func(t *testing.T, n *netHarness) {
			n.ctrl.hook(func(f *fakeCtrl) {
				f.closeAllFn = func() error {
					if n.s.Probe().Run.Running {
						t.Error("the run's requests are cut while it is live: they count as failures")
					}
					return nil
				}
			})
			if err := n.s.CloseAllConnections(); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"wake", func(t *testing.T, n *netHarness) { n.s.Resumed(); n.s.runPendingRecheck() }, false},
		{"our DNS", func(t *testing.T, n *netHarness) {
			if err := n.s.d.dns.Set(nil, []string{"223.5.5.5"}); err != nil {
				t.Fatal(err)
			}
			n.set(func(n *netHarness) { n.info.DNS = []string{"223.5.5.5"} })
			n.s.NetworkChanged()
			n.s.runPendingRecheck()
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			n := newNetHarness(t)
			p := probeHarness(t, st)
			d := p.s.d
			n.s.d.httpVia, n.s.d.httpDirect, n.s.d.httpDirect6, n.s.d.appDNS, n.s.d.stun = d.httpVia, d.httpDirect, d.httpDirect6, d.appDNS, d.stun
			startCore(t, n.harness)
			n.s.takeNetBaseline()
			started, release := holdSites(st, false)
			defer release()
			if err := n.s.ProbeAll(node, ""); err != nil {
				t.Fatal(err)
			}
			<-started
			c.do(t, n)
			state := n.s.Probe()
			if state.Run.Running != c.live || state.IP[node].Running != c.live {
				t.Fatalf("live = %v, want %v: %+v", state.Run.Running, c.live, state)
			}
			want := why[c.name].text()
			if !c.live && state.IP[node].Error != want {
				t.Errorf("error = %q, want %q", state.IP[node].Error, want)
			}
			for _, r := range state.Unlock[node].Results {
				if !c.live && r.Note != want {
					t.Errorf("%s: %q, want %q", r.Service, r.Note, want)
				}
			}
			release()
			waitRuns(t, n.harness)
			if ip := mainIP(n.s.Probe().IP[node]); (ip != "") != c.live {
				t.Errorf("address %q after the end", ip)
			}
		})
	}
}

// A run that starts while the core reloads its config is ended too: the
// reload resets the node it selected.
func TestProbeEndsWhenReloadFinishes(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	startCore(t, h)
	_, release := holdSites(st, false)
	defer release()
	h.ctrl.reloadFn = func(string) error { return h.s.ProbeAll(node, "") }
	h.s.opMu.Lock()
	err := h.s.reloadLocked()
	h.s.opMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if p := h.s.Probe(); p.Run.Running || p.IP[node].Error == "" {
		t.Fatalf("the run went on: %+v", p)
	}
}

// An update of the proxy providers that takes the node away ends its run,
// and nothing more is asked through what the core falls back to. The runs of
// other exits go on.
func TestProbeEndsWhenNodeIsGone(t *testing.T) {
	const other = "香港 01"
	for _, c := range []struct {
		name   string
		start  func(s *Service) error
		update func(s *Service) error
		gone   string
		live   bool
	}{
		{"one provider", func(s *Service) error { return s.ProbeAll(node, "") }, func(s *Service) error { return s.UpdateProxyProvider("airport") }, node, false},
		{"all providers", func(s *Service) error { return s.ProbeAll(node, "") }, (*Service).UpdateAllProxyProviders, node, false},
		{"found by a refresh", func(s *Service) error { return s.ProbeAll(node, "") }, func(s *Service) error {
			s.d.ctrl.(*fakeCtrl).pupdateFn()
			s.refreshProxies()
			return nil
		}, node, false},
		{"stability", func(s *Service) error { return s.ProbeStability(node) }, func(s *Service) error { return s.UpdateProxyProvider("airport") }, node, false},
		{"another node", func(s *Service) error { return s.ProbeAll(node, "") }, func(s *Service) error { return s.UpdateProxyProvider("airport") }, "美国 05", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			h := probeHarness(t, st)
			h.s.d.directProbe = directSites(st)
			all := []string{node, "美国 05"}
			h.ctrl.provide("airport", all...)
			h.ctrl.pupdateFn = func() {
				h.ctrl.provide("airport", slices.DeleteFunc(slices.Clone(all), func(n string) bool { return n == c.gone })...)
			}
			startCore(t, h)
			h.s.refreshProxies()
			started, release := holdSites(st, false)
			defer release()
			if err := c.start(h.s); err != nil {
				t.Fatal(err)
			}
			<-started
			// These wait for the probe group meanwhile.
			for _, target := range []string{other, model.ProbeDirect} {
				if err := h.s.ProbeIP(target, false); err != nil {
					t.Fatal(err)
				}
			}
			if !c.live {
				st.asked(true)
			}
			if err := c.update(h.s); err != nil {
				t.Fatal(err)
			}
			p := h.s.Probe()
			if p.Run.Running != c.live {
				t.Fatalf("live = %v, want %v: %+v", p.Run.Running, c.live, p)
			}
			release()
			p = waitRuns(t, h)
			for _, target := range []string{other, model.ProbeDirect} {
				if rep := p.IP[target]; mainIP(rep) != ipA || rep.Error != "" {
					t.Errorf("%s = %+v", target, rep)
				}
			}
			if c.live {
				if rep := p.IP[node]; mainIP(rep) != ipA || rep.Error != "" {
					t.Errorf("%s = %+v", node, rep)
				}
				return
			}
			if ip := mainIP(p.IP[node]); ip != "" {
				t.Errorf("address %q for a node that is gone", ip)
			}
			if got := p.IP[node].Error + p.Stability[node].Error; got != "节点已不存在，请重新选择出口" {
				t.Errorf("error = %q", got)
			}
			if got := st.asked(false); !slices.Equal(got, []string{hostCF, hostCF}) {
				t.Errorf("asked after the update: %q, want the two other exits' only", got)
			}
		})
	}
}

// A run that starts while the mode is being switched is ended too: its leak
// check reads the mode Lanflow is leaving.
func TestProbeEndsWhenModeSwitched(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(s *Service) error
		live bool
	}{
		{"mode", func(s *Service) error { return s.SetMode(model.ModeDirect) }, false},
		{"the same mode", func(s *Service) error { return s.SetMode(s.Status().Mode) }, true},
		{"settings", func(s *Service) error {
			set := s.Settings()
			set.Mode = model.ModeDirect
			return s.SaveSettings(set)
		}, false},
		{"other settings", func(s *Service) error {
			set := s.Settings()
			set.LogLevel = "debug"
			return s.SaveSettings(set)
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			h := probeHarness(t, st)
			startCore(t, h)
			_, release := holdSites(st, false)
			defer release()
			var began error
			h.ctrl.hook(func(f *fakeCtrl) {
				f.patchFn = func() error { began = h.s.ProbeAll(node, ""); return nil }
			})
			if err := c.do(h.s); err != nil || began != nil {
				t.Fatal(err, began)
			}
			p := h.s.Probe()
			if _, ok := p.IP[node]; !ok {
				t.Fatal("no run began")
			}
			if p.Run.Running != c.live {
				t.Fatalf("live = %v, want %v: %+v", p.Run.Running, c.live, p)
			}
		})
	}
}

// The same for a run that starts after the reload, before Status has the new
// mode, and for one that starts while the user closes all connections.
func TestProbeEndsWhenBegunMeanwhile(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(h *harness, begin func() error) error
		live bool
	}{
		{"reload", func(h *harness, begin func() error) error {
			h.s.opMu.Lock()
			defer h.s.opMu.Unlock()
			p, err := h.s.prepare(composeArgs{})
			if err != nil {
				return err
			}
			return h.s.reloadPreparedChecked(p, func(context.Context, bool) error { return begin() })
		}, false},
		{"close all", func(h *harness, begin func() error) error {
			h.ctrl.hook(func(f *fakeCtrl) { f.closeAllFn = begin })
			return h.s.CloseAllConnections()
		}, false},
		{"close all failed", func(h *harness, begin func() error) error {
			h.ctrl.hook(func(f *fakeCtrl) {
				f.closeAllFn = func() error { return errors.Join(begin(), errors.New("no answer")) }
			})
			_ = h.s.CloseAllConnections()
			return nil
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			h := probeHarness(t, st)
			startCore(t, h)
			_, release := holdSites(st, false)
			defer release()
			if err := c.do(h, func() error { return h.s.ProbeAll(node, "") }); err != nil {
				t.Fatal(err)
			}
			p := h.s.Probe()
			if _, ok := p.IP[node]; !ok {
				t.Fatal("no run began")
			}
			if p.Run.Running != c.live {
				t.Errorf("live = %v, want %v", p.Run.Running, c.live)
			}
		})
	}
}

// A recheck that closes the core's connections cuts those of a run that
// has started since it began, so it ends that run; when it closed none the
// run goes on.
func TestProbeEndsWhenRecheckClosesConnections(t *testing.T) {
	for _, failed := range []error{nil, errors.New("no answer")} {
		st := newSites()
		h := probeHarness(t, st)
		startCore(t, h)
		h.s.takeNetBaseline()
		_, release := holdSites(st, false)
		defer release()
		var began error
		h.ctrl.hook(func(f *fakeCtrl) {
			f.closeAllFn = func() error { began = h.s.ProbeAll(node, ""); return failed }
		})
		h.s.Resumed()
		h.s.runPendingRecheck()
		if began != nil {
			t.Fatal(began)
		}
		p := h.s.Probe()
		if _, ok := p.IP[node]; !ok {
			t.Fatal("no run began")
		}
		if live := failed != nil; p.Run.Running != live {
			t.Errorf("closing: %v; live = %v, want %v", failed, p.Run.Running, live)
		}
	}
}

// Without online only Cloudflare is asked, whatever it answers; its node is
// selected once and put into the exit cache.
func TestProbeIPOffline(t *testing.T) {
	for _, target := range []string{node, model.ProbeDirect} {
		for _, down := range []bool{false, true} {
			st := newSites()
			h := probeHarness(t, st)
			h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) { return st.client(), nil }
			startCore(t, h)
			if down {
				st.fail[hostCF] = timeoutErr{}
			}
			if err := h.s.ProbeIP(target, false); err != nil {
				t.Fatal(err)
			}
			if _, ok := h.s.Probe().IP[target]; !ok {
				t.Fatal("not registered")
			}
			p := waitRuns(t, h)
			rep := p.IP[target]
			if got := st.asked(false); !slices.Equal(got, []string{hostCF}) {
				t.Errorf("%s: asked %q, want Cloudflare alone", target, got)
			}
			if (mainIP(rep) == ipA) == down || (rep.Error != "") != down || len(rep.Sources) != 1 {
				t.Errorf("%s: report = %+v", target, rep)
			}
			if _, ok := p.Unlock[target]; ok || p.Run.Running {
				t.Errorf("%s: more than the address was checked: %+v", target, p)
			}
		}
	}
}

// ProbeIP with online asks what ProbeAll asks about the address.
func TestProbeIPOnline(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	startCore(t, h)
	if err := h.s.ProbeIP(node, true); err != nil {
		t.Fatal(err)
	}
	rep := waitRuns(t, h).IP[node]
	if got := st.asked(false, addressHosts...); len(got) != 3 || factOf(rep, model.SourceIPQuery).Score == nil || factOf(rep, model.SourceIPPure).Score == nil {
		t.Errorf("asked %q, report %+v", got, rep)
	}
}

// realProbeLoc is the fake locator with the real Probe.
type realProbeLoc struct {
	*fakeLoc
	real *locate.Locator
}

func (l realProbeLoc) Probe(ctx context.Context, sel locate.SelectFunc, port int, node string) (model.ExitInfo, error) {
	return l.real.Probe(ctx, sel, port, node)
}

// The automatic exit probe asks Cloudflare and nobody else, also when it
// does not answer: the proxy here refuses every connection.
func TestBackgroundProbeAsksCloudflareOnly(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Host)
		mu.Unlock()
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	u, _ := url.Parse(proxy.URL)
	port, _ := strconv.Atoi(u.Port())
	st := newSites()
	h := probeHarness(t, st)
	h.s.d.loc = realProbeLoc{h.loc, locate.New(filepath.Join(t.TempDir(), "exits.json"), "", "")}
	startCore(t, h)
	h.s.mu.Lock()
	h.s.state.probePort = port
	h.s.mu.Unlock()
	if err := h.s.probeNode(context.Background(), node); err == nil {
		t.Fatal("the probe got through a proxy that refuses")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) == 0 || slices.ContainsFunc(asked, func(h string) bool { return h != hostCF+":443" }) {
		t.Errorf("asked %q", asked)
	}
	if got := st.asked(false); len(got) != 0 {
		t.Errorf("and %q", got)
	}
}

func TestProbeSourceOff(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	set := h.s.Settings()
	set.Probe.IPQuery = false
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	startCore(t, h)
	rep, _ := probeAll(t, h, node)
	if got := st.asked(false, hostQuery); len(got) != 0 {
		t.Errorf("asked %q", got)
	}
	if f := factOf(rep, model.SourceIPQuery); f.Status != model.SourceOff || f.Millis != 0 {
		t.Errorf("IPQuery = %+v", f)
	}
	if factOf(rep, model.SourceIPPure).Status != model.SourceOK {
		t.Errorf("report = %+v", rep)
	}
}

// Three failures in a row pause a source; the runs in which nothing answers
// do not count, a pause ends by itself, and a 429 says how long it lasts.
func TestSourcePause(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	var mu sync.Mutex
	now := time.Now()
	h.s.d.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	pass := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	startCore(t, h)
	run := func() model.IPReport {
		t.Helper()
		if err := h.s.ProbeIP(node, true); err != nil {
			t.Fatal(err)
		}
		return waitRuns(t, h).IP[node]
	}
	asked := func() int { return len(st.asked(true, hostQuery)) }

	// The exit itself is down.
	for _, host := range addressHosts {
		st.fail[host] = 503
	}
	for range 4 {
		run()
	}
	if until, paused := h.s.pauses.Paused(model.SourceIPQuery); paused {
		t.Fatalf("paused until %v for an exit that was down", until)
	}
	st.set(func(st *sites) { st.fail = map[string]any{hostQuery: 503} })
	asked()
	run() // two requests, the retry included
	run()
	if n := asked(); n != 4 {
		t.Fatalf("%d requests in two runs", n)
	}
	rep := run()
	f := factOf(rep, model.SourceIPQuery)
	if f.Status != model.SourcePaused || !f.RetryAt.Equal(h.s.d.now().Round(0).Add(15*time.Minute)) || f.Millis != 0 || asked() != 0 {
		t.Fatalf("after the failures: %+v", f)
	}
	if mainIP(rep) != ipA || factOf(rep, model.SourceIPPure).Score == nil {
		t.Errorf("report = %+v", rep)
	}
	pass(15 * time.Minute)
	st.set(func(st *sites) { st.fail = map[string]any{} })
	if f := factOf(run(), model.SourceIPQuery); f.Status != model.SourceOK || asked() != 1 {
		t.Fatalf("after the pause: %+v", f)
	}

	st.set(func(st *sites) {
		st.fail[hostQuery], st.head = 429, http.Header{"Retry-After": {"120"}}
	})
	if f := factOf(run(), model.SourceIPQuery); f.Status != model.SourceLimited || !f.RetryAt.Equal(h.s.d.now().Add(2*time.Minute)) || asked() != 1 {
		t.Fatalf("429: %+v", f)
	}
	pass(119 * time.Second)
	if f := factOf(run(), model.SourceIPQuery); f.Status != model.SourcePaused || asked() != 0 {
		t.Fatalf("before Retry-After: %+v", f)
	}
	pass(time.Second)
	if run(); asked() != 1 {
		t.Error("not asked after Retry-After")
	}

	// Cloudflare is never paused.
	st.set(func(st *sites) { st.fail = map[string]any{hostCF: 503} })
	st.asked(true)
	for range 5 {
		run()
	}
	if got := st.asked(true, hostCF); len(got) != 5 {
		t.Errorf("Cloudflare was asked %d times in 5 runs", len(got))
	}
}

// No source answers: the address measured last is shown with what this
// machine knows about it.
func TestProbeLastKnown(t *testing.T) {
	st := newSites()
	for _, host := range addressHosts {
		st.fail[host] = errors.New("connection refused")
	}
	h := probeHarness(t, st)
	startCore(t, h)
	at := time.Now().Add(-3 * time.Hour)
	jp := model.Place{Country: "JP", City: "东京"}
	h.s.mu.Lock()
	h.s.state.exits[node] = model.ExitInfo{Node: node, Source: model.LocateProbe, Exit: model.EndpointInfo{IP: ipA, Place: &jp}, Place: &jp, MeasuredAt: at}
	h.s.mu.Unlock()
	rep, _ := probeAll(t, h, node)
	if rep.Error == "" || len(rep.Addresses) != 0 || rep.LastKnown == nil || !rep.LastKnownAt.Equal(at) {
		t.Fatalf("report = %+v", rep)
	}
	for _, s := range []string{"Cloudflare", "ipify", "IPQuery", "IPPure"} {
		if !strings.Contains(rep.Error, s) {
			t.Errorf("error %q lacks %s", rep.Error, s)
		}
	}
	// The place in the exit cache may come from an old trace: only the
	// database's counts, and one piece of evidence agrees with nothing.
	if a := rep.LastKnown; a.IP != ipA || a.Region != model.RegionUnknown || a.Place == nil || a.Place.Country != "US" || a.PlaceFrom != "GeoIP" || len(a.SeenBy) != 0 || a.Kind != model.IPKindDatacenter {
		t.Errorf("last known = %+v", a)
	}
	for _, f := range rep.Sources {
		if f.Score != nil {
			t.Errorf("%s has a score", f.Source)
		}
	}
	// A node that was never measured has nothing to show.
	if rep, _ := probeAll(t, h, "香港 01"); rep.LastKnown != nil || !rep.LastKnownAt.IsZero() || rep.Error == "" {
		t.Errorf("never measured: %+v", rep)
	}
}

// Without an address the services are asked all the same and each says how
// it went; only when nothing at all is answered is it the exit.
func TestProbeWithoutAddress(t *testing.T) {
	allOf := func(st *sites, err any) {
		for _, host := range append([]string{"1.1.1.1", "2606:4700:4700::1111", "[2606:4700:4700::1111]"}, addressHosts...) {
			st.fail[host] = err
		}
	}
	start := func(t *testing.T, st *sites) *harness {
		h := probeHarness(t, st)
		p := h.s.Settings().Probe
		p.MoreServices = true
		setProbe(t, h, p)
		startCore(t, h)
		return h
	}
	const dead = "经该出口的请求全部失败"

	t.Run("sources refuse", func(t *testing.T) {
		st := newSites()
		allOf(st, 403)
		h := start(t, st)
		rep, unlock := probeAll(t, h, node)
		reach := h.s.Probe().Reach[node]
		if len(rep.Addresses) != 0 || !strings.HasPrefix(rep.Error, "没有取得出口地址：") || unlock.Error != "" || reach.Error != "" {
			t.Errorf("report = %+v\nunlock = %+v\nreach = %+v", rep, unlock, reach)
		}
		if unlock.Done != len(unlockChecks) || reach.Done != len(reachChecks) || len(st.asked(false, reachHosts()...)) < len(reachChecks) {
			t.Errorf("not all services were asked: %d, %d", unlock.Done, reach.Done)
		}
		for _, r := range append(unlock.Results, reach.Results...) {
			if r.Status == model.UnlockPending || r.Status == model.UnlockError {
				t.Errorf("answered, but %+v", r)
			}
		}
		for _, f := range rep.Sources {
			want := model.SourceRefused
			if f.Source == model.SourceRegistry || f.Source == model.SourceRIPEstat || f.Source == model.SourcePTR {
				want = model.SourceSkipped // there is no address to ask about
			}
			if f.Status != want {
				t.Errorf("%s = %q, want %q", f.Source, f.Status, want)
			}
		}
	})
	t.Run("sources time out", func(t *testing.T) {
		st := newSites()
		allOf(st, timeoutErr{})
		h := start(t, st)
		rep, unlock := probeAll(t, h, node)
		if strings.Contains(rep.Error, dead) || unlock.Error != "" {
			t.Errorf("the services were answered: %q, %q", rep.Error, unlock.Error)
		}
	})
	t.Run("nothing answers", func(t *testing.T) {
		st := newSites()
		h := start(t, st)
		st.set(func(st *sites) { st.answer = nil })
		h.s.d.httpVia = func(int, time.Duration) *http.Client { return failingClient() }
		rep, unlock := probeAll(t, h, node)
		if !strings.HasPrefix(rep.Error, dead+"：") || !strings.Contains(rep.Error, "Cloudflare") || unlock.Error != dead || h.s.Probe().Reach[node].Error != dead {
			t.Errorf("errors: %q, %q", rep.Error, unlock.Error)
		}
		for _, r := range unlock.Results {
			if r.Status != model.UnlockError || r.Note == "" || r.Note == dead {
				t.Errorf("%+v", r)
			}
		}
		// A part of the check alone does not tell.
		probeIP(t, h, node, true)
		if rep := h.s.Probe().IP[node]; strings.Contains(rep.Error, dead) {
			t.Errorf("after ProbeIP alone: %q", rep.Error)
		}
	})
	t.Run("found over one family", func(t *testing.T) {
		st := newSites()
		withRegistry(st)
		for _, host := range addressHosts {
			st.fail[host] = 403
		}
		h := start(t, st)
		rep, _ := probeAll(t, h, node)
		if len(rep.Addresses) == 0 || rep.Error != "" || rep.Addresses[0].Registry == nil {
			t.Errorf("report = %+v", rep)
		}
	})
	t.Run("not asked", func(t *testing.T) {
		st := newSites()
		h := start(t, st)
		h.s.mu.Lock()
		h.s.state.probePort = 0
		h.s.mu.Unlock()
		rep, unlock := probeAll(t, h, node)
		if rep.Error != errProbePort.Error() || unlock.Error != rep.Error {
			t.Errorf("errors: %q, %q", rep.Error, unlock.Error)
		}
		for _, r := range append(unlock.Results, h.s.Probe().Reach[node].Results...) {
			if r.Status != model.UnlockError || r.Note != "未检测：探测端口不可用" {
				t.Errorf("%+v", r)
			}
		}
		if got := st.asked(false, reachHosts()...); len(got) != 0 {
			t.Errorf("asked %q", got)
		}
	})
}

// What was found about the direct exit is out of date once the network has
// changed, until it is checked again; a node's results are not touched.
func TestProbeDirectStale(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.s.probeRoundGap = time.Millisecond
	h.s.d.directProbe = directSites(st)
	startCore(t, h)
	for _, target := range []string{node, model.ProbeDirect} {
		probeAll(t, h, target)
		probeStability(t, h, target)
		if err := h.s.ProbeReach(target); err != nil {
			t.Fatal(err)
		}
		waitRuns(t, h)
	}
	stale := func(target string) []string {
		p := h.s.Probe()
		return []string{p.IP[target].Stale, p.Unlock[target].Stale, p.Reach[target].Stale, p.Stability[target].Stale}
	}
	none, all := []string{"", "", "", ""}, slices.Repeat([]string{"网络已变化，请重新检测"}, 4)
	if got := stale(model.ProbeDirect); !slices.Equal(got, none) {
		t.Fatalf("before: %q", got)
	}
	h.s.forgetDirect()
	if got := stale(model.ProbeDirect); !slices.Equal(got, all) {
		t.Errorf("the direct exit: %q", got)
	}
	if got := stale(node); !slices.Equal(got, none) {
		t.Errorf("a node: %q", got)
	}
	if rep := h.s.Probe().IP[model.ProbeDirect]; mainIP(rep) != ipA {
		t.Errorf("the result is gone: %+v", rep)
	}
	if err := h.s.ProbeUnlock(model.ProbeDirect); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, h)
	if got := stale(model.ProbeDirect); got[0] == "" || got[1] != "" {
		t.Errorf("after checking the services again: %q", got)
	}
	probeAll(t, h, model.ProbeDirect)
	if got := stale(model.ProbeDirect); got[0] != "" {
		t.Errorf("after checking again: %q", got)
	}
}

// Two addresses: a risk source's score stays with the one it saw.
func TestProbeTwoAddresses(t *testing.T) {
	st := newSites()
	st.ok[hostIPPure] = func(string) string { return strings.ReplaceAll(ippureOK(""), ipA, ipB) }
	h := probeHarness(t, st)
	startCore(t, h)
	rep, _ := probeAll(t, h, node)
	if len(rep.Addresses) != 2 || rep.Addresses[0].IP != ipA || rep.Addresses[1].IP != ipB {
		t.Fatalf("addresses = %+v", rep.Addresses)
	}
	if slices.Contains(rep.Addresses[0].SeenBy, model.SourceIPPure) || !slices.Equal(rep.Addresses[1].SeenBy, []string{model.SourceIPPure}) || factOf(rep, model.SourceIPPure).IP != ipB {
		t.Errorf("the other address's evidence reached the primary one: %+v", rep)
	}
}

// A score or a flag the source left out must not read as 0 or no.
func TestProbeRiskMissingFields(t *testing.T) {
	st := newSites()
	st.ok[hostIPPure] = func(string) string { return `{"ip":"` + ipA + `","fraudScore":null,"isResidential":false}` }
	st.ok[hostQuery] = func(string) string { return `{"ip":"` + ipA + `","risk":{"is_vpn":false}}` }
	h := probeHarness(t, st)
	startCore(t, h)
	rep, _ := probeAll(t, h, node)
	query, pure := factOf(rep, model.SourceIPQuery), factOf(rep, model.SourceIPPure)
	if query.Status != model.SourceOK || query.Score != nil || query.Proxy != nil || query.Datacenter != nil || query.VPN == nil {
		t.Errorf("IPQuery = %+v", query)
	}
	if pure.Status != model.SourceOK || pure.Score != nil || pure.Broadcast != nil || pure.Residential == nil {
		t.Errorf("IPPure = %+v", pure)
	}
}

// A measured exit keeps what the exit map says about its path, survives a
// cache file that cannot be written, and a chain's last clone is reached
// through the chain's group.
func TestProbeExitCache(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	clone := profile.ChainClonePrefix + "x"
	h.ctrl.proxies[clone] = controller.Proxy{Name: clone, Type: "Shadowsocks"}
	h.ctrl.proxies["我的链"] = controller.Proxy{Name: "我的链", Type: "Selector", Now: clone, All: []string{clone}}
	startCore(t, h)
	h.loc.recordErr = errors.New("disk full")
	h.s.mu.Lock()
	h.s.state.exits[clone] = model.ExitInfo{Node: clone, ChainHops: 2, Entry: &model.EndpointInfo{IP: "101.89.12.40"}}
	h.s.state.exitEntry[clone] = "101.89.12.40"
	h.s.mu.Unlock()
	rep, _ := probeAll(t, h, clone)
	if mainIP(rep) != ipA || rep.Error != "" {
		t.Fatalf("report = %+v", rep)
	}
	h.s.mu.Lock()
	info, entry := h.s.state.exits[clone], h.s.state.exitEntry[clone]
	h.s.mu.Unlock()
	if info.Exit.IP != ipA || info.Entry == nil || info.Entry.IP != "101.89.12.40" || info.ChainHops != 2 || entry != "101.89.12.40" {
		t.Errorf("exit = %+v, entry %q", info, entry)
	}
	h.ctrl.mu.Lock()
	defer h.ctrl.mu.Unlock()
	if !slices.Contains(h.ctrl.selected, [2]string{probeGroup, "我的链"}) || slices.Contains(h.ctrl.selected, [2]string{probeGroup, clone}) {
		t.Errorf("selected %v", h.ctrl.selected)
	}
	for _, l := range h.s.AppLogs() {
		if strings.Contains(l.Payload, ipA) || strings.Contains(l.Payload, clone) {
			t.Errorf("the log names the exit: %q", l.Payload)
		}
	}
}

// While another probe holds the probe group a run waits and then gives up;
// stopping it does not wait.
func TestProbeWaitsForGroup(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	startCore(t, h)
	h.s.probeExitMu.Lock()
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := st.asked(false); len(got) != 0 {
		t.Errorf("asked %q without the group", got)
	}
	_ = h.s.StopProbe()
	if !waitFor(func() bool { return !h.s.Probe().Run.Running }) {
		t.Error("the run did not stop")
	}
	h.s.probeExitMu.Unlock()
	if rep, _ := probeAll(t, h, node); mainIP(rep) != ipA {
		t.Errorf("after the wait: %+v", rep)
	}
}

// ProbeUnlock reports results one by one and finishes with every service
// judged; a second run while one is going is refused.
func TestProbeUnlock(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	startCore(t, h)
	started, release := holdSites(st, false)
	if err := h.s.ProbeUnlock("香港 01"); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.s.ProbeUnlock("香港 01"); err == nil {
		t.Fatal("second run must be refused while the first runs")
	}
	release()
	p := waitRuns(t, h)
	rep := p.Unlock["香港 01"]
	if rep.Error != "" || rep.Done != len(unlockChecks) || len(rep.Results) != len(unlockChecks) || rep.CheckedAt.IsZero() {
		t.Fatalf("report = %+v", rep)
	}
	for _, r := range rep.Results {
		if r.Status == model.UnlockPending || r.Status == model.UnlockError {
			t.Errorf("%s = %+v", r.Service, r)
		}
	}
	if _, ok := p.IP["香港 01"]; ok {
		t.Error("the address was checked too")
	}
}

// Round says which reports come from the same run: those of one ProbeAll. It
// is there from the start and stays when the run fails or is stopped.
func TestProbeRound(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	startCore(t, h)
	set := h.s.Settings().Probe
	set.MoreServices = true
	setProbe(t, h, set)
	rounds := func(target string) [3]uint64 {
		p := h.s.Probe()
		return [3]uint64{p.IP[target].Round, p.Unlock[target].Round, p.Reach[target].Round}
	}
	ran := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		waitRuns(t, h)
	}

	probeAll(t, h, node)
	first := rounds(node)
	if first[0] == 0 || first[1] != first[0] || first[2] != first[0] {
		t.Fatalf("one ProbeAll: %v", first)
	}
	last := first[0]
	for i, part := range []func() error{
		func() error { return h.s.ProbeIP(node, false) },
		func() error { return h.s.ProbeUnlock(node) },
		func() error { return h.s.ProbeReach(node) },
	} {
		before := rounds(node)
		ran(part())
		after := rounds(node)
		if after[i] <= last {
			t.Errorf("part %d: %v after %v", i, after, before)
		}
		last, before[i] = after[i], after[i]
		if after != before {
			t.Errorf("part %d changed another: %v, want %v", i, after, before)
		}
	}

	// While it goes on, and after a stop.
	started, release := holdSites(st, false)
	defer release()
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	<-started
	same := func(when string) {
		t.Helper()
		if r := rounds(node); r[0] <= last || r[1] != r[0] || r[2] != r[0] {
			t.Errorf("%s: %v, the last one was %d", when, r, last)
		}
	}
	same("running")
	_ = h.s.StopProbe()
	same("stopped")
	waitRuns(t, h)
	last = rounds(node)[0]

	// Nothing could be asked.
	h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) { return nil, errors.New("no interface") }
	ran(h.s.ProbeAll(model.ProbeDirect, ""))
	if r := rounds(model.ProbeDirect); r[0] <= last || r[1] != r[0] || r[2] != r[0] || h.s.Probe().IP[model.ProbeDirect].Error == "" {
		t.Errorf("failed: %v, the last one was %d", r, last)
	}
}
