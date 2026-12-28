package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/sysdns"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/profile"
)

// The harness's clients (newHarness) are plain ones: what a test does not
// expect to be asked for, such as a network list, must not reach the network.
func init() {
	tr := http.DefaultTransport.(*http.Transport)
	dial := tr.DialContext
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(addr)
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, fmt.Errorf("a test dials %s", addr)
		}
		return dial(ctx, network, addr)
	}
}

// ---- controller ----

type fakeCtrl struct {
	mu       sync.Mutex
	proxies  map[string]controller.Proxy
	conns    controller.Connections
	rules    []controller.Rule
	provs    map[string]controller.RuleProvider
	patches  []controller.ConfigPatch
	selected [][2]string
	unfixed  []string
	unfixErr error
	reloads  int
	reloadFn func(path string) error
	// Set through hook; each runs in the middle of its call.
	selectFn   func(ctx context.Context, group string) error
	patchFn    func() error
	closeAllFn func() error
	version    string
	configs    controller.Configs
	configsErr error
	trafficC   chan controller.Traffic
	connsC     chan controller.Connections
	logsC      chan controller.Log
	// connIntervals are the intervals of every StreamConnections call.
	connIntervals []time.Duration
	// connActive counts the connections streams open now; connMaxActive is
	// the most that were ever open at once (one, when replacements wait).
	connActive, connMaxActive int

	// proxy providers. As with the core, their nodes are not in proxies: a
	// name in both is a node of the configuration besides (provide).
	pprovs   map[string]controller.ProxyProvider
	pprovErr error    // of ProxyProviders
	pupdated []string // UpdateProxyProvider calls
	pchecked []string // HealthCheckProvider calls
	// pupdateFn, when set, runs at the start of every UpdateProxyProvider.
	pupdateFn func()
	// delayFn, when set, answers ProxyDelay (default: 100 ms for every node).
	delayFn func(name string) (int, error)
	// delayCtxFn, when set, answers ProxyDelay instead, and records nothing.
	delayCtxFn func(ctx context.Context, name string) (int, error)
	// dnsAnswers, when set, is what DNSQuery returns (default one fake-ip).
	dnsAnswers []string
	// closedIDs are the CloseConnection calls.
	closedIDs []string
	// delays records the (url, timeout) of every ProxyDelay call.
	delays [][2]string
	// UpdateGeo tracking and optional injection.
	geoUpdates  int
	updateGeoFn func() error
}

func newFakeCtrl() *fakeCtrl {
	return &fakeCtrl{
		version:  "v1.19.33",
		proxies:  map[string]controller.Proxy{},
		trafficC: make(chan controller.Traffic, 16),
		connsC:   make(chan controller.Connections, 16),
		logsC:    make(chan controller.Log, 16),
	}
}

// hook sets the hooks of f while the service runs.
func (f *fakeCtrl) hook(fn func(f *fakeCtrl)) { f.mu.Lock(); fn(f); f.mu.Unlock() }

func (f *fakeCtrl) Version(context.Context) (string, error) { return f.version, nil }
func (f *fakeCtrl) Configs(context.Context) (controller.Configs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.configs, f.configsErr
}
func (f *fakeCtrl) PatchConfigs(_ context.Context, p controller.ConfigPatch) error {
	f.mu.Lock()
	f.patches = append(f.patches, p)
	fn := f.patchFn
	f.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return nil
}
func (f *fakeCtrl) ReloadConfig(_ context.Context, path string) error {
	f.mu.Lock()
	f.reloads++
	fn := f.reloadFn
	f.mu.Unlock()
	if fn != nil {
		return fn(path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg struct {
		Tun struct {
			Enable bool `yaml:"enable"`
		} `yaml:"tun"`
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return err
	}
	f.mu.Lock()
	f.configs.Tun.Enable = cfg.Tun.Enable
	f.mu.Unlock()
	return nil
}
func (f *fakeCtrl) UpdateGeo(context.Context) error {
	f.mu.Lock()
	f.geoUpdates++
	fn := f.updateGeoFn
	f.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return nil
}
func (f *fakeCtrl) Proxies(context.Context) (map[string]controller.Proxy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]controller.Proxy, len(f.proxies))
	for k, v := range f.proxies {
		out[k] = v
	}
	return out, nil
}
func (f *fakeCtrl) SelectProxy(ctx context.Context, group, name string) error {
	f.mu.Lock()
	fn := f.selectFn
	f.mu.Unlock()
	if fn != nil {
		if err := fn(ctx, group); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selected = append(f.selected, [2]string{group, name})
	if p, ok := f.proxies[group]; ok {
		p.Now = name
		if p.Type == "URLTest" || p.Type == "Fallback" {
			p.Fixed = name
		}
		f.proxies[group] = p
	}
	return nil
}
func (f *fakeCtrl) UnfixProxy(_ context.Context, group string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unfixed = append(f.unfixed, group)
	if f.unfixErr != nil {
		return f.unfixErr
	}
	if p, ok := f.proxies[group]; ok {
		p.Fixed = ""
		f.proxies[group] = p
	}
	return nil
}
func (f *fakeCtrl) ProxyDelay(ctx context.Context, name, url string, timeout time.Duration) (int, error) {
	f.mu.Lock()
	fn, ctxFn := f.delayFn, f.delayCtxFn
	f.delays = append(f.delays, [2]string{url, timeout.String()})
	f.mu.Unlock()
	if ctxFn != nil {
		return ctxFn(ctx, name)
	}
	d, err := 100, error(nil)
	if fn != nil {
		d, err = fn(name)
	}
	// Like the kernel, record the result in the node's history (0 = failed).
	f.mu.Lock()
	if p, ok := f.proxies[name]; ok {
		rec := d
		if err != nil {
			rec = 0
		}
		p.History = append(append([]controller.DelayHistory(nil), p.History...), controller.DelayHistory{Time: time.Now(), Delay: rec})
		f.proxies[name] = p
	}
	f.mu.Unlock()
	return d, err
}
func (f *fakeCtrl) GroupDelay(context.Context, string, string, time.Duration) (map[string]int, error) {
	return map[string]int{}, nil
}
func (f *fakeCtrl) Rules(context.Context) ([]controller.Rule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]controller.Rule(nil), f.rules...), nil
}
func (f *fakeCtrl) DisableRules(context.Context, map[int]bool) error { return nil }
func (f *fakeCtrl) RuleProviders(context.Context) (map[string]controller.RuleProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.provs, nil
}
func (f *fakeCtrl) UpdateRuleProvider(context.Context, string) error { return nil }
func (f *fakeCtrl) ProxyProviders(context.Context) (map[string]controller.ProxyProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.pprovs), f.pprovErr
}

// provide makes nodes those of the provider name alone, as the core lists
// them: GET /proxies has them only as members of groups.
func (f *fakeCtrl) provide(name string, nodes ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := controller.ProxyProvider{Name: name, Type: "Proxy", VehicleType: "HTTP"}
	for _, n := range nodes {
		delete(f.proxies, n)
		p.Proxies = append(p.Proxies, controller.Proxy{Name: n, Type: "Shadowsocks", Provider: name})
	}
	if f.pprovs == nil {
		f.pprovs = map[string]controller.ProxyProvider{}
	}
	f.pprovs[name] = p
}
func (f *fakeCtrl) UpdateProxyProvider(_ context.Context, name string) error {
	f.mu.Lock()
	fn := f.pupdateFn
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pupdated = append(f.pupdated, name)
	if p, ok := f.pprovs[name]; ok {
		p.UpdatedAt = time.Now()
		f.pprovs[name] = p
	}
	return nil
}
func (f *fakeCtrl) HealthCheckProvider(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pchecked = append(f.pchecked, name)
	return nil
}
func (f *fakeCtrl) Connections(context.Context) (controller.Connections, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns, nil
}
func (f *fakeCtrl) CloseConnection(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closedIDs = append(f.closedIDs, id)
	return nil
}
func (f *fakeCtrl) CloseAllConnections(context.Context) error {
	f.mu.Lock()
	fn := f.closeAllFn
	f.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return nil
}
func (f *fakeCtrl) DNSQuery(context.Context, string, string) (controller.DNSResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.dnsAnswers) > 0 {
		var out controller.DNSResult
		for _, a := range f.dnsAnswers {
			out.Answer = append(out.Answer, controller.DNSAnswer{Data: a})
		}
		return out, nil
	}
	return controller.DNSResult{Answer: []controller.DNSAnswer{{Data: "198.18.0.5"}}}, nil
}
func (f *fakeCtrl) FlushDNSCache(context.Context) error    { return nil }
func (f *fakeCtrl) FlushFakeIPCache(context.Context) error { return nil }
func (f *fakeCtrl) StreamTraffic(ctx context.Context, fn func(controller.Traffic)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case t := <-f.trafficC:
			fn(t)
		}
	}
}
func (f *fakeCtrl) StreamMemory(ctx context.Context, _ func(controller.Memory)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *fakeCtrl) StreamLogs(ctx context.Context, _ string, fn func(controller.Log)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case l := <-f.logsC:
			fn(l)
		}
	}
}
func (f *fakeCtrl) StreamConnections(ctx context.Context, interval time.Duration, fn func(controller.Connections)) error {
	f.mu.Lock()
	f.connIntervals = append(f.connIntervals, interval)
	f.connActive++
	if f.connActive > f.connMaxActive {
		f.connMaxActive = f.connActive
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.connActive--
		f.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case c := <-f.connsC:
			fn(c)
		}
	}
}

// ---- manager ----

type fakeMgr struct {
	mu       sync.Mutex
	running  bool
	starts   int
	stops    int
	startErr error
	startFn  func(spec core.Spec) error      // when set, decides each Start (cores tests)
	readyFn  func(ctx context.Context) error // when set, each Start waits for it without mu
	adopts   int
	adoptErr error
	adoptFn  func() error              // when set, instead of adoptErr
	adoptCtx func(ctx context.Context) // when set, called with that of each Adopt
	onStop   func()                    // when set, called on each Stop of a running core (cores tests)
	runner   core.Runner
	specs    []core.Spec
	crashCh  chan error
}

func newFakeMgr() *fakeMgr { return &fakeMgr{crashCh: make(chan error, 4)} }

func (m *fakeMgr) Start(ctx context.Context, spec core.Spec) error {
	m.mu.Lock()
	ready := m.readyFn
	m.mu.Unlock()
	if ready != nil {
		if err := ready(ctx); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.starts++
	m.specs = append(m.specs, spec)
	if m.startFn != nil {
		if err := m.startFn(spec); err != nil {
			return err
		}
	} else if m.startErr != nil {
		return m.startErr
	}
	m.running = true
	return nil
}
func (m *fakeMgr) Stop(context.Context) error {
	m.mu.Lock()
	wasRunning := m.running
	if m.running {
		m.stops++
	}
	m.running = false
	onStop := m.onStop
	m.mu.Unlock()
	if wasRunning && onStop != nil {
		onStop()
	}
	return nil
}
func (m *fakeMgr) Adopt(ctx context.Context, spec core.Spec, r core.Runner) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.adopts++
	m.runner = r
	if m.adoptCtx != nil {
		m.adoptCtx(ctx)
	}
	err := m.adoptErr
	if m.adoptFn != nil {
		err = m.adoptFn()
	}
	if err != nil {
		return err
	}
	m.specs = append(m.specs, spec)
	m.running = true
	return nil
}
func (m *fakeMgr) SetRunner(r core.Runner) {
	if p, ok := r.(*privilegedRunner); ok {
		r = p.Runner // the tests look at which one it is
	}
	m.mu.Lock()
	m.runner = r
	m.mu.Unlock()
}
func (m *fakeMgr) Running() bool         { m.mu.Lock(); defer m.mu.Unlock(); return m.running }
func (m *fakeMgr) Crashes() <-chan error { return m.crashCh }

// crash simulates an unexpected exit.
func (m *fakeMgr) crash(err error) {
	m.mu.Lock()
	m.running = false
	m.mu.Unlock()
	m.crashCh <- err
}

// ---- core tools ----

type namedRunner struct{ name string }

func (namedRunner) Start(context.Context, core.Spec) error { return nil }
func (namedRunner) Stop(context.Context) error             { return nil }
func (namedRunner) Running() bool                          { return false }
func (namedRunner) Exited() <-chan error                   { return nil }

type fakeCore struct {
	mu          sync.Mutex
	bin         string
	findErr     error
	validateErr error
	validated   []string
	findFn      func(custom string) (string, error) // when set, replaces bin/findErr (coredl tests)
	versionFn   func(bin string) (string, error)    // when set, replaces the fixed version
	validateFn  func(ctx context.Context) error     // when set, answers Validate, without mu
}

func (c *fakeCore) FindBinary(custom string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.findFn != nil {
		return c.findFn(custom)
	}
	if c.findErr != nil {
		return "", c.findErr
	}
	return c.bin, nil
}
func (c *fakeCore) Version(_ context.Context, bin string) (string, error) {
	c.mu.Lock()
	fn := c.versionFn
	c.mu.Unlock()
	if fn != nil {
		return fn(bin)
	}
	return "v1.19.33", nil
}
func (c *fakeCore) Validate(ctx context.Context, _, _, config string) error {
	c.mu.Lock()
	c.validated = append(c.validated, config)
	fn, err := c.validateFn, c.validateErr
	c.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return err
}
func (c *fakeCore) ExecRunner() core.Runner   { return namedRunner{"exec"} }
func (c *fakeCore) HelperRunner() core.Runner { return namedRunner{"helper"} }

// ---- system proxy ----

type fakeSys struct {
	mu              sync.Mutex
	state           sysproxy.State
	sets            int
	clears          int
	getErr          error
	snaps, restores int
	pacSets         int
}

func (f *fakeSys) Set(host string, port int, bypass []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets++
	f.state = sysproxy.State{Enabled: true, Host: host, Port: port, Bypass: bypass}
	return nil
}
func (f *fakeSys) Clear() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clears++
	f.state = sysproxy.State{}
	return nil
}
func (f *fakeSys) SetPAC(url string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if url == "" {
		f.clears++
	} else {
		f.pacSets++
	}
	f.state.PACURL = url
	return nil
}
func (f *fakeSys) Get() (sysproxy.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, f.getErr
}
func (f *fakeSys) Snapshot() (sysproxy.Saved, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snaps++
	return sysproxy.Saved(fmt.Sprintf(`{"enabled":%v,"host":%q,"port":%d,"pac":%q}`, f.state.Enabled, f.state.Host, f.state.Port, f.state.PACURL)), nil
}
func (f *fakeSys) Restore(s sysproxy.Saved) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restores++
	var st struct {
		Enabled bool
		Host    string
		Port    int
		PAC     string
	}
	if err := json.Unmarshal(s, &st); err != nil {
		return err
	}
	f.state = sysproxy.State{Enabled: st.Enabled, Host: st.Host, Port: st.Port, PACURL: st.PAC}
	return nil
}

// counts returns how often the proxy was set and released (cleared or
// restored to its saved state).
func (f *fakeSys) counts() (sets, clears int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sets, f.clears + f.restores
}

// ---- system DNS ----

type fakeDNS struct {
	mu       sync.Mutex
	servers  []string // nil = automatic
	sets     int
	restores int
}

func (f *fakeDNS) Supported() bool { return true }
func (f *fakeDNS) Snapshot() (sysdns.Saved, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return json.Marshal(f.servers)
}
func (f *fakeDNS) Set(_ sysdns.Saved, servers []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets++
	f.servers = append([]string(nil), servers...)
	return nil
}
func (f *fakeDNS) Restore(s sysdns.Saved, ours []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.servers, ours) {
		return nil
	}
	f.restores++
	return json.Unmarshal(s, &f.servers)
}
func (f *fakeDNS) get() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.servers
}

// ---- helper ----

type fakeHelper struct {
	mu         sync.Mutex
	installed  bool
	installs   []helper.InstallOptions // every Install call (coredl tests)
	installErr error
	removeErr  error
	checkErr   error                   // when set, Check returns it (version mismatch tests)
	slow       int                     // Check times out this many more times
	bundled    string                  // last SetBundled path
	core       string                  // when set, the core it was installed with: CheckCore refuses others
	also       string                  // the core before core, which it still accepts
	registers  []helper.InstallOptions // every Register call that prompted; installErr ends them too
}

func (h *fakeHelper) CheckCore(_ context.Context, bin string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.core != "" && h.core != bin && h.also != bin {
		return helper.ErrCoreMismatch
	}
	return nil
}

func (h *fakeHelper) refuses() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.installed && h.slow == 0 && h.checkErr == nil
}

func (h *fakeHelper) Check(context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.slow > 0 {
		h.slow--
		return fmt.Errorf("%w: %w", helper.ErrNotRunning, timeoutErr{})
	}
	if h.checkErr != nil {
		return h.checkErr
	}
	if !h.installed {
		return helper.ErrNotRunning
	}
	return nil
}
func (h *fakeHelper) SetBundled(_ context.Context, path string) error {
	h.mu.Lock()
	h.bundled = path
	h.mu.Unlock()
	return nil
}
func (h *fakeHelper) Register(_ context.Context, o helper.InstallOptions) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.installed || h.checkErr != nil {
		return helper.ErrCannotRegister
	}
	if h.core == "" || o.CoreBin == h.core || o.CoreBin == h.also {
		return nil
	}
	h.registers = append(h.registers, o)
	if h.installErr != nil {
		return h.installErr
	}
	h.core, h.also = o.CoreBin, h.core
	return nil
}
func (h *fakeHelper) Install(_ context.Context, o helper.InstallOptions) error {
	h.mu.Lock()
	h.installs = append(h.installs, o)
	if h.installErr != nil {
		h.mu.Unlock()
		return h.installErr
	}
	h.installed = true
	h.checkErr = nil
	if h.core != "" {
		h.core, h.also = o.CoreBin, ""
	}
	h.mu.Unlock()
	return nil
}
func (h *fakeHelper) Uninstall(context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.removeErr != nil {
		return h.removeErr
	}
	h.installed, h.checkErr = false, nil
	return nil
}

// ---- locator ----

type fakeLoc struct {
	mu       sync.Mutex
	probed   []string
	recorded []string // nodes passed to Record
	// directErr, when set, decides whether Direct fails (public IP retry tests).
	directErr func() error
	// known is what Lookup answers by address; recordErr is Record's.
	known     map[string]model.EndpointInfo
	recordErr error
	note      string // the PathNote of Analyze
	countries map[string]string
}

func (l *fakeLoc) Guess(node string) model.ExitInfo {
	if strings.Contains(node, "东京") {
		p := model.Place{Country: "JP", City: "东京", Lat: 35.68, Lon: 139.69}
		return model.ExitInfo{Node: node, Place: &p, Source: model.LocateName}
	}
	return model.ExitInfo{Node: node, Source: model.LocateUnknown}
}
func (l *fakeLoc) Countries() map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]string{}
	maps.Copy(out, l.countries)
	return out
}
func (l *fakeLoc) Probe(ctx context.Context, sel locate.SelectFunc, _ int, node string) (model.ExitInfo, error) {
	l.mu.Lock()
	l.probed = append(l.probed, node)
	l.mu.Unlock()
	if err := sel(ctx, node); err != nil {
		return model.ExitInfo{}, err
	}
	p := model.Place{Country: "HK", City: "香港"}
	return model.ExitInfo{Node: node, Place: &p, Source: model.LocateProbe, Colo: "HKG"}, nil
}
func (l *fakeLoc) Record(node string, tr locate.TraceResult, measuredAt time.Time, _ time.Duration) (model.ExitInfo, error) {
	l.mu.Lock()
	l.recorded = append(l.recorded, node)
	l.mu.Unlock()
	return model.ExitInfo{Node: node, Source: model.LocateProbe, Exit: model.EndpointInfo{IP: tr.IP}, Colo: tr.Colo, MeasuredAt: measuredAt}, l.recordErr
}
func (l *fakeLoc) Direct(context.Context) (model.EndpointInfo, error) {
	if l.directErr != nil {
		if err := l.directErr(); err != nil {
			return model.EndpointInfo{}, err
		}
	}
	return model.EndpointInfo{IP: "1.2.3.4"}, nil
}
func (l *fakeLoc) Analyze(info *model.ExitInfo, entryIP string, hops int) {
	info.Entry = &model.EndpointInfo{IP: entryIP}
	info.ChainHops = hops
	info.Path, info.PathNote = model.PathDirect, l.note
}
func (l *fakeLoc) Lookup(ip string) model.EndpointInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	info := l.known[ip]
	info.IP = ip
	return info
}

// ---- profile store ----

type fakeStore struct {
	mu          sync.Mutex
	subs        []model.Subscription
	current     string
	content     map[string][]byte
	ovs         []model.Override
	rules       []model.CustomRule
	manualNodes []model.ManualNode
	chains      []model.ProxyChain
	aggs        map[string]model.AggregateSpec
	aggTpls     []model.AggregateTemplate
	nextID      int
}

func newFakeStore() *fakeStore {
	return &fakeStore{content: map[string][]byte{}, aggs: map[string]model.AggregateSpec{}}
}

func (s *fakeStore) AggregateSpec(id string) (model.AggregateSpec, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	spec, ok := s.aggs[id]
	return spec.Clone(), ok
}
func (s *fakeStore) AggregateTemplates() ([]model.AggregateTemplate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.AggregateTemplate{}, s.aggTpls...), nil
}
func (s *fakeStore) SetAggregateTemplates(list []model.AggregateTemplate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aggTpls = append([]model.AggregateTemplate(nil), list...)
	return nil
}
func (s *fakeStore) SetAggregateSpec(id string, spec model.AggregateSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.subs {
		if x.ID == id {
			s.aggs[id] = spec.Clone()
			return nil
		}
	}
	return errors.New("no such subscription")
}

func (s *fakeStore) List() []model.Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]model.Subscription(nil), s.subs...)
	for i := range out {
		out[i].Current = out[i].ID == s.current
	}
	return out
}
func (s *fakeStore) Get(id string) (model.Subscription, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.subs {
		if x.ID == id {
			x.Current = id == s.current
			return x, true
		}
	}
	return model.Subscription{}, false
}
func (s *fakeStore) Current() (model.Subscription, bool) {
	s.mu.Lock()
	cur := s.current
	s.mu.Unlock()
	if cur == "" {
		return model.Subscription{}, false
	}
	return s.Get(cur)
}
func (s *fakeStore) SetCurrent(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = id
	return nil
}
func (s *fakeStore) Put(sub model.Subscription) (model.Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sub.ID == "" {
		s.nextID++
		sub.ID = fmt.Sprintf("s%d", s.nextID)
		s.subs = append(s.subs, sub)
		return sub, nil
	}
	for i := range s.subs {
		if s.subs[i].ID == sub.ID {
			s.subs[i] = sub
			return sub, nil
		}
	}
	s.subs = append(s.subs, sub)
	return sub, nil
}
func (s *fakeStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.subs {
		if s.subs[i].ID == id {
			s.subs = append(s.subs[:i], s.subs[i+1:]...)
			break
		}
	}
	delete(s.content, id)
	delete(s.aggs, id)
	s.removeOverride(id)
	return nil
}

// removeOverride drops the entry id and its selections; caller holds mu.
func (s *fakeStore) removeOverride(id string) {
	for i := range s.ovs {
		if s.ovs[i].ID == id {
			s.ovs = append(s.ovs[:i], s.ovs[i+1:]...)
			break
		}
	}
	for i := range s.subs {
		var keep []string
		for _, x := range s.subs[i].Overrides {
			if x != id {
				keep = append(keep, x)
			}
		}
		s.subs[i].Overrides = keep
	}
}
func (s *fakeStore) Content(id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.content[id]
	if !ok {
		return nil, errors.New("no content")
	}
	return d, nil
}
func (s *fakeStore) SetContent(id string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.content[id] = data
	return nil
}
func (s *fakeStore) Override(key string) string {
	o, ok := s.GetOverride(key)
	if !ok {
		return ""
	}
	return o.Text
}
func (s *fakeStore) SetOverride(key, typ, text string) error {
	if text == "" {
		return s.DeleteOverride(key)
	}
	o, ok := s.GetOverride(key)
	if !ok {
		o = model.Override{ID: key, Name: key, Enabled: true, Global: key == "global", Source: model.OverrideLocal}
	}
	o.Text = text
	o.Type = ""
	if typ == model.OverrideJS {
		o.Type = model.OverrideJS
	}
	if _, err := s.PutOverride(o); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.subs {
		if s.subs[i].ID == key && !slices.Contains(s.subs[i].Overrides, key) {
			s.subs[i].Overrides = append(s.subs[i].Overrides, key)
		}
	}
	return nil
}
func (s *fakeStore) Overrides() []model.Override {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.Override(nil), s.ovs...)
}
func (s *fakeStore) GetOverride(id string) (model.Override, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.ovs {
		if o.ID == id {
			return o, true
		}
	}
	return model.Override{}, false
}
func (s *fakeStore) PutOverride(o model.Override) (model.Override, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o.ID == "" {
		s.nextID++
		o.ID = fmt.Sprintf("o%d", s.nextID)
		s.ovs = append(s.ovs, o)
		return o, nil
	}
	for i := range s.ovs {
		if s.ovs[i].ID == o.ID {
			s.ovs[i] = o
			return o, nil
		}
	}
	s.ovs = append(s.ovs, o)
	return o, nil
}
func (s *fakeStore) DeleteOverride(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeOverride(id)
	return nil
}
func (s *fakeStore) MoveOverride(id string, delta int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.ovs {
		if s.ovs[i].ID != id {
			continue
		}
		j := min(max(i+delta, 0), len(s.ovs)-1)
		o := s.ovs[i]
		s.ovs = append(s.ovs[:i], s.ovs[i+1:]...)
		s.ovs = append(s.ovs[:j], append([]model.Override{o}, s.ovs[j:]...)...)
		return nil
	}
	return errors.New("no such override")
}
func (s *fakeStore) CustomRules() []model.CustomRule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.CustomRule(nil), s.rules...)
}
func (s *fakeStore) SetCustomRules(r []model.CustomRule) ([]model.CustomRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]model.CustomRule(nil), r...)
	for i := range out {
		if out[i].ID == "" {
			s.nextID++
			out[i].ID = fmt.Sprintf("r%d", s.nextID)
		}
	}
	s.rules = out
	return append([]model.CustomRule(nil), out...), nil
}
func (s *fakeStore) ManualNodes() []model.ManualNode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.CloneManualNodes(s.manualNodes)
}
func (s *fakeStore) ProxyChains() []model.ProxyChain {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.CloneProxyChains(s.chains)
}
func (s *fakeStore) SetProxyChains(chains []model.ProxyChain) ([]model.ProxyChain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := model.CloneProxyChains(chains)
	for i := range out {
		if out[i].ID == "" {
			s.nextID++
			out[i].ID = fmt.Sprintf("c%d", s.nextID)
		}
	}
	s.chains = out
	return model.CloneProxyChains(out), nil
}
func (s *fakeStore) SetManualNodes(nodes []model.ManualNode) ([]model.ManualNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := model.CloneManualNodes(nodes)
	if out == nil {
		out = []model.ManualNode{}
	}
	for i := range out {
		if out[i].ID == "" {
			s.nextID++
			out[i].ID = fmt.Sprintf("m%d", s.nextID)
		}
	}
	s.manualNodes = out
	return model.CloneManualNodes(out), nil
}

// ---- composer ----

type fakeProf struct {
	mu       sync.Mutex
	fetched  profile.Fetched
	fetchErr error
	inputs   []profile.Input
	// raw answers FetchRaw by URL (an aggregate subscription's sources);
	// a URL not in it fails.
	raw map[string]profile.Fetched
}

func (p *fakeProf) Compose(in profile.Input) (profile.Output, error) {
	p.mu.Lock()
	p.inputs = append(p.inputs, in)
	p.mu.Unlock()
	if strings.Contains(in.GlobalOverride, "BAD") || strings.Contains(in.SubOverride, "BAD") {
		return profile.Output{}, errors.New("覆写 YAML 有误")
	}
	var layers strings.Builder
	for _, l := range in.Overrides {
		if strings.Contains(l.Text, "BAD") {
			return profile.Output{}, errors.New(l.Name + "覆写 YAML 有误")
		}
		// A script layer fails the compose when it does not compile, as the
		// real composer does (docs/design.md §6.9).
		if l.Type == model.OverrideJS {
			if err := profile.CheckOverrideScript(l.Text); err != nil {
				return profile.Output{}, errors.New(l.Name + "覆写脚本有误：" + err.Error())
			}
		}
		fmt.Fprintf(&layers, "# %s\n%s", l.Name, l.Text)
	}
	y := fmt.Sprintf("# sub\n%s# global\n%s%s# port %d\ntun:\n  enable: %t\n", in.Subscription, in.GlobalOverride, layers.String(), in.Managed.MixedPort, in.Managed.TUN)
	var lines []model.RuntimeLine
	for _, l := range strings.Split(strings.TrimSuffix(y, "\n"), "\n") {
		lines = append(lines, model.RuntimeLine{Text: l, Source: "订阅"})
	}
	out := profile.Output{YAML: []byte(y), Lines: lines}
	for i := range in.CustomRules { // nothing in front of them
		out.CustomIndex = append(out.CustomIndex, i)
	}
	return out, nil
}
func (p *fakeProf) Diff(a, b []byte) []model.DiffLine {
	return []model.DiffLine{{Op: '-', Text: string(a)}, {Op: '+', Text: string(b)}}
}
func (p *fakeProf) Fetch(context.Context, *http.Client, string, string) (profile.Fetched, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fetched, p.fetchErr
}
func (p *fakeProf) FetchRaw(_ context.Context, _ *http.Client, url, _ string) (profile.Fetched, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, ok := p.raw[url]
	if !ok {
		return profile.Fetched{}, errors.New("HTTP 404")
	}
	return f, nil
}
func (p *fakeProf) CheckYAML(data []byte) error {
	if !strings.Contains(string(data), "proxies") {
		return errors.New("不是 Clash/Mihomo 格式的订阅")
	}
	return nil
}

// ---- harness ----

type harness struct {
	s      *Service
	ctrl   *fakeCtrl
	mgr    *fakeMgr
	core   *fakeCore
	sys    *fakeSys
	dns    *fakeDNS
	helper *fakeHelper
	stray  *fakeStray
	loc    *fakeLoc
	store  *fakeStore
	prof   *fakeProf
	dir    string
	taken  map[int]bool // ports another program listens on
	tunOf  string       // another client's TUN interface, "" for none
	vpn    *fakeVPN
	ts     *fakeTS
}

// fakeVPN is the aTrust detector.
type fakeVPN struct {
	mu    sync.Mutex
	info  atrust.Info
	calls int
}

func (f *fakeVPN) set(i atrust.Info) { f.mu.Lock(); f.info = i; f.mu.Unlock() }
func (f *fakeVPN) detect(context.Context, func(string) bool) atrust.Info {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.info
}

// fakeTS is the Tailscale detector.
type fakeTS struct {
	mu   sync.Mutex
	info tailscale.Info
}

func (f *fakeTS) set(i tailscale.Info) { f.mu.Lock(); f.info = i; f.mu.Unlock() }
func (f *fakeTS) detect(context.Context, func(string) bool) tailscale.Info {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.info
}

// fakeStray is a core the previous run left (takeover.go).
type fakeStray struct {
	mu      sync.Mutex
	found   bool
	tun     bool
	stops   int
	fail    int // this many Stops fail first: the helper is silent
	stopTUN bool
	helper  *fakeHelper // one that refuses to be connected to stops nothing, and Stop says nothing of it
}

func (f *fakeStray) Find(context.Context, string) (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.found, f.tun
}

func (f *fakeStray) Stop(_ context.Context, _ string, tun bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	f.stopTUN = tun
	if f.fail > 0 {
		f.fail--
		return errors.New("无法连接权限组件（context deadline exceeded）")
	}
	if tun && f.helper != nil && f.helper.refuses() {
		return nil // as realStray does
	}
	f.found = false
	return nil
}

// nextDeps is what the Service that comes after s has of the system: the same,
// without what s, which may still be at work, keeps there of its own.
func nextDeps(s *Service) deps {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.d
	d.coreDL = nil
	return d
}

// newHarness builds a service on fakes with one stored subscription.
func newHarness(t testingT, prepare func(h *harness)) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{
		ctrl: newFakeCtrl(), mgr: newFakeMgr(), core: &fakeCore{bin: "/fake/mihomo"},
		sys: &fakeSys{}, dns: &fakeDNS{}, helper: &fakeHelper{}, stray: &fakeStray{}, loc: &fakeLoc{}, store: newFakeStore(), prof: &fakeProf{}, dir: dir, taken: map[int]bool{}, vpn: &fakeVPN{}, ts: &fakeTS{},
	}
	sub, _ := h.store.Put(model.Subscription{Name: "测试机场", Source: "url", URL: "https://example.com/sub"})
	_ = h.store.SetContent(sub.ID, []byte("proxies: []\n"))
	_ = h.store.SetCurrent(sub.ID)
	h.ctrl.proxies = sampleProxies()
	h.stray.helper = h.helper
	if prepare != nil {
		prepare(h)
	}
	d := deps{
		ctrl: h.ctrl, mgr: h.mgr, core: h.core, sys: h.sys, dns: h.dns, helper: h.helper, loc: h.loc, store: h.store, prof: h.prof,
		netinfo:    func(context.Context) (model.NetInfo, error) { return model.NetInfo{LANIP: "192.168.1.23"}, nil },
		httpDirect: func(time.Duration) *http.Client { return &http.Client{} },
		httpVia:    func(int, time.Duration) *http.Client { return &http.Client{} },
		// No test dials out; one that is about dialing sets its own.
		dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("no dialing in tests") },
		// The direct exit is checked with whatever httpDirect the test set.
		directProbe: func(_ context.Context, timeout time.Duration) (*http.Client, error) {
			return h.s.d.httpDirect(timeout), nil
		},
		freePort:  func() (int, error) { return 40000, nil },
		portInUse: func(p int, _ bool) bool { return h.taken[p] },
		otherTUN:  func(context.Context) (string, bool) { return h.tunOf, h.tunOf != "" },
		vpnDetect: h.vpn.detect,
		tsDetect:  h.ts.detect,
		stray:     h.stray,
		diagCommands: func(context.Context) map[string]string {
			return map[string]string{"routes.txt": "default 192.168.1.1 en0\nfetched https://sub.example.com/link/abc?token=zzz9"}
		},
		now: time.Now,
	}
	s, err := newServiceWith(Options{DataDir: dir, LogDir: dir, CacheDir: dir, ResourceDir: dir}, d)
	if err != nil {
		t.Fatalf("newServiceWith: %v", err)
	}
	h.s = s
	t.Cleanup(s.Shutdown)
	return h
}

// testingT is the subset of *testing.T the harness needs.
type testingT interface {
	Helper()
	TempDir() string
	Fatalf(format string, args ...any)
	Cleanup(func())
}

func sampleProxies() map[string]controller.Proxy {
	nodes := []string{"香港 01", "东京 03", "美国 05"}
	m := map[string]controller.Proxy{
		"DIRECT": {Name: "DIRECT", Type: "Direct"},
		"REJECT": {Name: "REJECT", Type: "Reject"},
	}
	for i, n := range nodes {
		m[n] = controller.Proxy{Name: n, Type: "Shadowsocks", UDP: true, History: []controller.DelayHistory{{Delay: 100 + i}}}
	}
	m["美国 05"] = controller.Proxy{Name: "美国 05", Type: "Trojan", History: []controller.DelayHistory{{Delay: 0}}}
	m["自动选择"] = controller.Proxy{Name: "自动选择", Type: "URLTest", Now: "香港 01", All: nodes}
	m["节点选择"] = controller.Proxy{Name: "节点选择", Type: "Selector", Now: "东京 03", All: append([]string{"自动选择"}, nodes...)}
	m["流媒体"] = controller.Proxy{Name: "流媒体", Type: "Selector", Now: "节点选择", All: []string{"节点选择", "香港 01"}}
	m[probeGroup] = controller.Proxy{Name: probeGroup, Type: "Selector", Hidden: true, Now: "DIRECT", All: append([]string{"DIRECT"}, nodes...)}
	m["GLOBAL"] = controller.Proxy{Name: "GLOBAL", Type: "Selector", Now: "节点选择",
		All: []string{"DIRECT", "REJECT", "香港 01", "东京 03", "美国 05", "自动选择", "节点选择", "流媒体", probeGroup}}
	return m
}

// waitFor polls cond for up to 10 s: what takes half a second here takes over
// 2 s under the race detector on a CI runner. It returns as soon as cond holds.
func waitFor(cond func() bool) bool {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}

// timeoutErr is a net.Error timeout, as a ping to a slow helper returns.
type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }
