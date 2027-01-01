package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/profile"
)

const (
	startTimeout    = 40 * time.Second
	validateTimeout = 20 * time.Second
	ctrlTimeout     = 10 * time.Second

	// Crash recovery exponential backoff & circuit breaker defaults (P1-1A).
	crashBackoffBase  = 1 * time.Second
	crashBackoffMax   = 16 * time.Second
	crashWindow       = 5 * time.Minute
	crashMaxAttempts  = 5
	crashHealthyReset = 60 * time.Second

	// Graceful connection drain defaults on stop/restart (P2-2).
	defaultDrainWait         = 1500 * time.Millisecond
	defaultDrainPoll         = 150 * time.Millisecond
	defaultDrainCloseTimeout = 500 * time.Millisecond
)

var errNoSubscription = i18n.Error("还没有订阅。请先在「订阅」页导入订阅，再启动内核。")

// ---- composition ----

// composeArgs selects the inputs of one composition. Zero values mean
// "use what is stored"; pointers override one layer (override preview/save).
type composeArgs struct {
	subID string // "" = current subscription
	// ov, when set, takes the place of the override-list entry with its ID
	// (appended when new) for this composition (override preview/save).
	ov *model.Override
	// ovs, when set, is the whole override list for this composition
	// (loading lanflow.yaml) instead of the stored one.
	ovs *[]model.Override
	// subOverrides, when set, is the subscription's override selection for
	// this composition instead of the stored one.
	subOverrides   *[]string
	custom         []model.CustomRule
	useRules       bool               // custom is authoritative even when nil
	manualNodes    []model.ManualNode // overrides stored manual nodes when useManualNodes
	useManualNodes bool
	chains         []model.ProxyChain // overrides stored proxy chains when useChains
	useChains      bool
	settings       *model.Settings // nil = current settings
	content        []byte          // nil = stored content of subID
	itself         bool            // for no user: prepared.itself
	says           bool            // prepared.says
	tun            *bool           // whether TUN is on; nil = composesTUNLocked
}

// buildInput assembles profile.Input from the store and settings. It reads
// the store (disk) and must not be called with mu held.
func (s *Service) buildInput(a composeArgs) (profile.Input, model.Subscription, error) {
	manualNodes := s.d.store.ManualNodes()
	if a.useManualNodes {
		manualNodes = a.manualNodes
	}
	manualNodes, lockedNodes := s.usableNodes(manualNodes)
	var sub model.Subscription
	var ok bool
	if a.subID == "" {
		sub, ok = s.d.store.Current()
	} else {
		sub, ok = s.d.store.Get(a.subID)
	}
	if !ok && (a.subID != "" || len(manualNodes) == 0) {
		return profile.Input{}, sub, errNoSubscription
	}
	data := a.content
	if data == nil && ok {
		var err error
		data, err = s.d.store.Content(sub.ID)
		if err != nil {
			return profile.Input{}, sub, fmt.Errorf(i18n.T("读取订阅「%s」的内容失败：%v"), sub.Name, err)
		}
	}
	s.mu.Lock()
	set := copySettings(s.state.settings)
	probe := s.state.probePort
	co := s.state.coexist
	tsInfo := s.state.tailscale
	sysDNS := s.state.net.DNS
	if a.settings != nil {
		set = *a.settings
	}
	tun := s.composesTUNLocked(set)
	locked := s.lockedAuth
	s.mu.Unlock()
	if a.tun != nil {
		tun = *a.tun
	}
	set.Advanced.Authentication = locked.effective(set.Advanced.Authentication)
	layerSub := sub
	if a.subOverrides != nil {
		layerSub.Overrides = *a.subOverrides
	}
	list := s.d.store.Overrides()
	if a.ovs != nil {
		list = *a.ovs
	}
	in := profile.Input{
		Subscription: data,
		SubName:      sub.Name, // a script override receives it as profileName
		// 脚本里 console.log 的内容进运行日志（debug 级），方便排查脚本；
		// applog 写入时统一脱敏，总量由脚本的打印上限约束。日志行沿用英文，
		// 与运行日志的其它条目一致（i18n 的中文门禁也只接受 T/Error/Tf）。
		ScriptLog:   func(layer, line string) { s.alog.Debugf("override script %s: %s", layer, line) },
		Overrides:   profile.Layers(substituteOverride(list, a.ov), layerSub),
		CustomRules: s.d.store.CustomRules(),
		ManualNodes: manualNodes,
		LockedNodes: lockedNodes,
		ProxyChains: s.d.store.ProxyChains(),
		DNS:         set.DNS,
		Sniffer:     set.Sniffer,
		Geo:         mirroredGeo(set), // the download mirror applies to geox-url (mirror.go)
		Managed: profile.Managed{
			MixedPort: set.MixedPort,
			AllowLAN:  set.AllowLAN,
			Mode:      set.Mode,
			LogLevel:  set.LogLevel,
			TUN:       tun,
			TUNStack:  composeTUNStack(set.TUNStack, set.CoreVersion),
			ProbePort: probe,
			IPv6:      set.Advanced.IPv6,
		},
		Advanced: set.Advanced,
	}
	in.Coexist = coexistInput(co, set, sysDNS)
	in.Tailscale = tailscaleInput(tsInfo, set, sysDNS)
	if n := in.Tailscale.Node; n != nil {
		n.AuthKey = s.tailscaleAuthKey() // the keychain; tailscale_builtin.go
	}
	in.Capture = s.captureInput(set) // capture.go
	if a.useRules {
		in.CustomRules = a.custom
	}
	if a.useChains {
		in.ProxyChains = a.chains
	}
	return in, sub, nil
}

// composesTUNLocked reports whether the config made of set turns TUN on: the
// helper has to be there to start a core with it. For a core that it runs
// already only set counts: that it was slow to answer the last look, or does not
// fit any more, does not turn off a TUN in use. mu must be held.
func (s *Service) composesTUNLocked(set model.Settings) bool {
	return set.TUN && (s.state.helperOK || s.state.tunRunner && s.state.st.Core == model.CoreRunning)
}

// substituteOverride returns list with o in place of the entry of the same
// ID (appended when none has it); a nil o leaves the list as is.
func substituteOverride(list []model.Override, o *model.Override) []model.Override {
	if o == nil {
		return list
	}
	out := append([]model.Override(nil), list...)
	for i := range out {
		if out[i].ID == o.ID {
			out[i] = *o
			return out
		}
	}
	return append(out, *o)
}

// prepared is a composed and validated config waiting to be committed.
type prepared struct {
	out profile.Output
	ids ruleIDs // where the custom rules are in out (rulemap.go)
	tmp string  // a uniquely named temp file next to runtime.yaml
	// itself: Lanflow loads it without anybody asking (renewTUNLocked), and
	// says: who has it loaded tells the user when the VPN is down after it.
	itself, says bool
	// inputs, layers, tun and node are what out was made of (runtimeInputs). last: out is
	// what runtime.yaml has already; held: it lacks passwords that the user
	// could have read, and does not run, for that reason (keystart.go).
	inputs map[string]string
	layers map[string]string
	tun    bool
	node   bool
	last   bool
	held   error
}

// discard removes a prepared file that will not be committed.
func (p prepared) discard() {
	if p.tmp != "" {
		os.Remove(p.tmp)
	}
}

// prepare composes and validates (mihomo -t) the config, writing it to a
// uniquely named temp file next to the runtime file, so concurrent prepares
// (an import's check, a reload) never share or delete each other's file.
// The current runtime file is untouched; commit or discard the result.
func (s *Service) prepare(a composeArgs) (prepared, error) { return s.prepareCtx(s.rootCtx, a) }

// prepareCtx is prepare for a start that can be cancelled.
func (s *Service) prepareCtx(ctx context.Context, a composeArgs) (prepared, error) {
	if err := s.waitGeoReadyCtx(ctx); err != nil {
		return prepared{}, err
	}
	noKey := s.localVault() == nil
	in, _, err := s.buildInput(a)
	if err != nil {
		return prepared{}, err
	}
	if noKey && usesSealed(in) && s.localVault() != nil {
		return s.prepareCtx(ctx, a) // unlocked meanwhile, which waits for opMu: this is a check of an import
	}
	in.SkipLines = true
	out, err := s.d.prof.Compose(in)
	if err != nil {
		return prepared{}, err
	}
	for _, w := range out.Warnings {
		s.alog.Infof("compose: %s", w)
	}
	s.mu.Lock()
	bin := s.state.coreBin
	set := copySettings(s.state.settings)
	s.mu.Unlock()
	if a.settings != nil {
		set = *a.settings
	}
	p := prepared{ids: composedRuleIDs(in.CustomRules, out), itself: a.itself, says: a.says,
		inputs: inputsOf(in, set), layers: layersOf(in.Coexist, in.Tailscale), tun: in.Managed.TUN, node: in.Tailscale.Node != nil}
	if usesSealed(in) {
		want := s.keyWanted()
		if want != nil {
			var kept runtimeInputs
			var config []byte
			if kept, config, p.last = s.runtimeFits(in, p.inputs, a, out.YAML); p.last {
				p.layers, p.node, out.YAML = kept.Layers, kept.Node, config
			}
		}
		if !p.last {
			p.held, p.inputs = want, nil
		}
	}
	p.out = out
	if bin == "" {
		return prepared{}, errors.New(coreMissingText(s.Settings().CorePath, core.ErrNotFound))
	}
	if err := os.MkdirAll(s.workDir, 0o700); err != nil {
		return prepared{}, fmt.Errorf(i18n.T("无法创建内核工作目录：%v"), err)
	}
	f, err := fsx.CreateTemp(s.runtime, 0o600)
	if err != nil {
		return prepared{}, fmt.Errorf(i18n.T("写入运行时配置失败：%v"), err)
	}
	p.tmp = f.Name()
	_, werr := f.Write(out.YAML)
	if werr == nil {
		werr = fsx.Sync(f) // commit is then a bare rename
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		p.discard()
		return prepared{}, fmt.Errorf(i18n.T("写入运行时配置失败：%v"), werr)
	}
	vctx, cancel := s.ctrlCtx(ctx, validateTimeout)
	defer cancel()
	if err := s.d.core.Validate(vctx, bin, s.workDir, p.tmp); err != nil {
		p.discard()
		return prepared{}, fmt.Errorf(i18n.T("配置未通过内核校验：%v"), err)
	}
	return p, nil
}

// commit moves the prepared file over runtime.yaml in one rename, keeping a
// copy of the previous one as runtime.yaml.bak, and records the composed
// lines. runtime.yaml exists at every moment. The core has not taken the
// config yet: state.ruleIDs stays until it has (setRunningRules). opMu must
// be held.
func (s *Service) commit(p prepared) error {
	if p.held != nil {
		p.discard()
		return p.held
	}
	bak := s.runtime + ".bak"
	kept := ruleMaps{}
	if old, err := os.ReadFile(s.runtime); err == nil {
		if ids, ok := s.loadRuleMapsLocked()[configKey(old)]; ok {
			kept[configKey(old)] = ids
		}
		if err := fsx.WriteFile(bak, old, 0o600); err != nil {
			p.discard()
			return fmt.Errorf(i18n.T("备份运行时配置失败：%v"), err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		p.discard()
		return fmt.Errorf(i18n.T("备份运行时配置失败：%v"), err)
	} else {
		os.Remove(bak) // no previous config: nothing to roll back to
	}
	kept[configKey(p.out.YAML)] = p.ids
	s.saveRuleMapsLocked(kept)
	if err := fsx.Rename(p.tmp, s.runtime); err != nil {
		p.discard()
		return fmt.Errorf(i18n.T("写入运行时配置失败：%v"), err)
	}
	icons, rd, dialers := parseRuntimeMeta(p.out.YAML)
	sum := sha256.Sum256(p.out.YAML)
	s.mu.Lock()
	s.state.runtimeHash = sum
	s.state.runtimeLayers = p.layers
	s.state.hasRuntime = true
	s.state.runtimeDNS = rd
	s.state.runtimeLines = nil // annotated on demand (RuntimeConfig): one entry per line adds up
	s.state.groupIcons = icons
	s.state.dialers = dialers
	s.mu.Unlock()
	s.noteChainWarnings(p.out.ChainNotes)
	return nil
}

// parseRuntimeMeta extracts proxy-groups icons, dns settings, and dialer-proxy
// metadata in a single yaml.Unmarshal pass outside Service.mu.
func parseRuntimeMeta(yamlText []byte) (icons map[string]string, rd runtimeDNS, dialers dialerMap) {
	var doc struct {
		Groups []struct {
			Name string `yaml:"name"`
			Icon string `yaml:"icon"`
		} `yaml:"proxy-groups"`
		DNS struct {
			Listen string `yaml:"listen"`
			Mode   string `yaml:"enhanced-mode"`
			Range  string `yaml:"fake-ip-range"`
		} `yaml:"dns"`
		Proxies []struct {
			Name   string `yaml:"name"`
			Dialer string `yaml:"dialer-proxy"`
		} `yaml:"proxies"`
		Providers map[string]struct {
			Dialer   string `yaml:"dialer-proxy"`
			Override struct {
				Dialer string `yaml:"dialer-proxy"`
			} `yaml:"override"`
		} `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(yamlText, &doc); err != nil {
		var te *yaml.TypeError
		if !errors.As(err, &te) {
			return nil, runtimeDNS{}, dialerMap{}
		}
	}
	for _, g := range doc.Groups {
		if icon := strings.TrimSpace(g.Icon); icon != "" && g.Name != "" {
			if icons == nil {
				icons = map[string]string{}
			}
			icons[g.Name] = icon
		}
	}
	rd = runtimeDNS{Listen: strings.TrimSpace(doc.DNS.Listen), FakeIP: doc.DNS.Mode == "fake-ip"}
	if _, n, err := net.ParseCIDR(strings.TrimSpace(doc.DNS.Range)); err == nil {
		rd.FakeRange = n
	}
	for _, p := range doc.Proxies {
		if d := strings.TrimSpace(p.Dialer); d != "" && p.Name != "" {
			if dialers.nodes == nil {
				dialers.nodes = map[string]string{}
			}
			dialers.nodes[p.Name] = d
		}
	}
	for name, pv := range doc.Providers {
		d := strings.TrimSpace(pv.Override.Dialer)
		if d == "" {
			d = strings.TrimSpace(pv.Dialer)
		}
		if d != "" {
			if dialers.providers == nil {
				dialers.providers = map[string]string{}
			}
			dialers.providers[name] = d
		}
	}
	return icons, rd, dialers
}

// readRuntimeLocked learns from runtime.yaml what commit keeps of a config
// that it writes. opMu must be held.
func (s *Service) readRuntimeLocked() {
	raw, err := os.ReadFile(s.runtime)
	if err != nil {
		return
	}
	icons, rd, dialers := parseRuntimeMeta(raw)
	sum := sha256.Sum256(raw)
	s.mu.Lock()
	s.state.runtimeHash, s.state.hasRuntime, s.state.runtimeLines = sum, true, nil
	s.state.runtimeLayers = nil
	s.state.runtimeDNS, s.state.groupIcons = rd, icons
	s.state.dialers = dialers
	s.mu.Unlock()
}

// rollback restores runtime.yaml.bak over runtime.yaml (one rename) after a
// failed reload; without a backup there is nothing to restore.
func (s *Service) rollback() error {
	bak := s.runtime + ".bak"
	if _, err := os.Stat(bak); err != nil {
		return nil
	}
	if err := fsx.Rename(bak, s.runtime); err != nil {
		return fmt.Errorf("restore runtime config: %w", err) // logged only
	}
	s.mu.Lock()
	s.state.runtimeLayers = nil
	s.mu.Unlock()
	return nil
}

// ---- core lifecycle ----

// StartCore composes, validates and starts the core. On a phone it returns an
// AuthError, having done nothing, while the user has yet to allow the VPN.
func (s *Service) StartCore() error {
	s.wish.Store(wishOn)
	ctx := asUserStart(s.startScope())
	if err := s.needVPN(); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	defer s.byUser()()
	if s.startCancelled(ctx) {
		return nil // while it waited: nothing was touched yet
	}
	s.mu.Lock()
	s.resetCrashRecoveryLocked()
	s.mu.Unlock()
	return s.startedForUser(ctx, s.startLockedCtx(ctx))
}

// startLocked starts the core; opMu must be held. A running core is
// restarted. It returns nil without a running core when CancelStart ended
// the start (or, on a phone, the user stopped the VPN or does not allow it):
// a caller that goes on with the core asks running first.
func (s *Service) startLocked() error { return s.startLockedCtx(s.startScope()) }

// startLockedCtx is startLocked for a start requested earlier (startScope).
func (s *Service) startLockedCtx(ctx context.Context) error {
	if s.running() && (s.goesWithHelper() || s.helperLost()) {
		return s.restartLockedCtx(ctx) // it may be gone already: the port is waited for then
	}
	err := s.startStepsLocked(ctx)
	if err != nil && !errors.Is(err, errStartCancelled) && (s.goesWithHelper() || s.helperLost()) {
		err = s.startStepsLocked(ctx) // it was to start through a helper that has gone since
	}
	if errors.Is(err, errStartCancelled) {
		err = s.abandonStartLocked(err)
		s.logOp("cancel the core's start", err)
		return err
	}
	if errors.Is(err, core.ErrVPNMissing) || vpnStopped(err) {
		s.handleExternalStopLocked(err) // for the user to allow, or stopped by them: no failure
		return nil
	}
	if s.vpnLeftLocked(err) {
		return nil
	}
	s.logOp("start core", err)
	return err
}

// vpnLeft reports whether err is of a VPN that iOS or Android took down for
// something else, another VPN app say. No start of Lanflow's own comes after
// that: it would take the VPN back from the app the user turned to.
func vpnLeft(err error) bool {
	return onPhone() && (errors.Is(err, core.ErrVPNTaken) || errors.Is(err, core.ErrVPNEnded))
}

// vpnStopped reports whether err is of a VPN that was stopped from the system,
// by the user as far as it says.
func vpnStopped(err error) bool {
	return onPhone() && (errors.Is(err, core.ErrUserStop) || errors.Is(err, core.ErrVPNRevoked))
}

// notForConfig reports whether err says nothing about the config that was to
// start: there was no VPN for it, or not for long.
func notForConfig(err error) bool {
	return errors.Is(err, core.ErrVPNMissing) || vpnStopped(err) || vpnLeft(err)
}

// vpnLeftLocked leaves the core stopped and says why, when that is vpnLeft.
// opMu must be held.
func (s *Service) vpnLeftLocked(cause error) bool {
	if !vpnLeft(cause) {
		return false
	}
	s.handleExternalStopLocked(cause)
	if errors.Is(cause, core.ErrVPNTaken) {
		s.tellVPNTaken(cause)
	} else {
		s.tellVPNEnded(cause)
	}
	return true
}

// coreNotStopped is a core that was to be stopped, for good or for a new start,
// and may still run.
type coreNotStopped struct{ error }

func stopFailed(cause error) error {
	return &coreNotStopped{fmt.Errorf(i18n.T("停止内核失败：%v"), cause)}
}

// abandonStartLocked leaves the core stopped after CancelStart ended its
// start: the core that had come up meanwhile, or that StartCore was about to
// replace, is stopped, and nothing keeps pointing the system at it. cause is
// what the start returned: a coreLeftError makes this one fail. opMu must be
// held.
func (s *Service) abandonStartLocked(cause error) error {
	ran := s.d.mgr.Running()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	err := s.stopCoreProcess(ctx)
	cancel()
	if err != nil {
		return s.failStart(stopFailed(err), model.CoreError)
	}
	g := s.coreDownLocked()
	if ran && g.helper {
		s.noteRootStopped()
	}
	s.em.emit(TopicStatus, TopicConns, TopicExits, TopicProxies)
	s.pushAndroidExternalState()
	var left *coreLeftError
	if errors.As(cause, &left) {
		return s.failStart(stopFailed(left.err), model.CoreError)
	}
	if g.proxyErr != nil {
		return fmt.Errorf(i18n.T("内核已停止，但关闭系统代理失败：%v。请在系统设置中手动关闭代理。"), g.proxyErr)
	}
	return nil
}

// startStepsLocked is what startLockedCtx does to start the core. It returns
// errStartCancelled, with nothing cleaned up, when CancelStart ended it.
func (s *Service) startStepsLocked(ctx context.Context) error {
	if s.rootCtx.Err() != nil {
		return errors.New(i18n.T("Lanflow 正在退出，内核不再启动。"))
	}
	if err := s.waitGeoReadyCtx(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.resolveBinaryLocked()
	s.mu.Unlock()
	if err := s.keyHold(ctx); err != nil {
		return s.heldLocked(err)
	}
	s.mu.Lock()
	bin := s.state.coreBin
	set := copySettings(s.state.settings)
	helperOK := false
	prev := s.state.st.Core
	if bin != "" {
		s.setCoreLocked(model.CoreStarting, "")
	}
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	s.pushAndroidExternalState()
	if bin == "" {
		return errors.New(coreMissingText(set.CorePath, core.ErrNotFound))
	}
	if set.TUN {
		helperOK = s.helperTakes(ctx, bin)
	}
	if s.goesWithHelper() { // and the core it ran holds the port a little longer
		s.helperWent()
	}
	s.tellHelperStale() // known before, while TUN went on with it, say
	fail := s.failStartOf(ctx)
	if err := s.waitStartPortCtx(ctx, set, helperOK, prev); err != nil {
		return fail(err, model.CoreError)
	}
	// compose with Tailscale's interface when it is already up
	if info, ok := scanUntil(s, ctx, s.scanTailscale); ok {
		s.storeTailscale(info, true)
	}
	// compose with aTrust's routes when it is already running
	if info, ok := scanUntil(s, ctx, s.scanCoexist); ok {
		s.storeCoexist(info)
	}
	p, err := s.prepareCtx(ctx, composeArgs{})
	if err != nil {
		if errors.Is(err, errNoSubscription) {
			return fail(err, model.CoreStopped)
		}
		return fail(err, model.CoreError)
	}
	renews := renewalOf(ctx)
	if s.startCancelled(ctx) || renews != nil && s.stopping.Load() > 0 {
		p.discard()
		return errStartCancelled
	}
	if p.held != nil { // the helper went, or something was saved, since keyHold
		p.discard()
		s.noteHeld()
		return fail(p.held, model.CoreStopped)
	}
	if p.last {
		p.ids = s.runtimeRuleIDsLocked()
		s.mu.Lock()
		s.state.probePort = probePortOf(p.out.YAML)
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.state.keyHeld = false
	prevHash := s.state.runtimeHash
	prevHas := s.state.hasRuntime
	prevDNS := s.state.runtimeDNS
	prevIcons := s.state.groupIcons
	prevDialers := s.state.dialers
	s.mu.Unlock()
	prevMaps := s.loadRuleMapsLocked()
	if err := s.commit(p); err != nil {
		return fail(err, model.CoreError)
	}
	launchErr := s.launchLockedCtx(ctx, bin, set, helperOK, prev)
	// The config is not what these are about, and it never ran.
	var notTaken *vpnNotTaken
	untried := errors.Is(launchErr, errStartCancelled) || notForConfig(launchErr) || errors.As(launchErr, &notTaken)
	if launchErr == nil {
		if s.running() {
			s.tookConfig(p.out.YAML)
			s.ranLocked(p)
		}
		return nil
	}
	// P1-1B: Automatic single-shot fallback to runtime.yaml.bak when launch fails.
	if s.rootCtx.Err() != nil {
		return launchErr
	}
	bak := s.runtime + ".bak"
	if _, statErr := os.Stat(bak); statErr != nil {
		return launchErr
	}
	if !untried && s.lacksLockedAuth(bak) {
		s.alog.Warnf("start core: not rolling back, the backup has no proxy authentication")
		return launchErr
	}
	if rerr := s.rollback(); rerr != nil {
		s.alog.Errorf("start core: rollback runtime config: %v", rerr)
		return launchErr
	}
	s.restoreRuleMapsLocked(prevMaps)
	if prevHas {
		s.mu.Lock()
		s.state.runtimeHash, s.state.hasRuntime, s.state.runtimeLines = prevHash, prevHas, nil
		s.state.runtimeDNS, s.state.groupIcons = prevDNS, prevIcons
		s.state.dialers = prevDialers
		s.mu.Unlock()
	} else {
		s.readRuntimeLocked()
	}
	if untried {
		// With the backup back in its place, the next start does not take the
		// config for the last one that worked.
		return launchErr
	}
	s.alog.Warnf("start core failed (%v); rolled back runtime.yaml to backup and retrying once", launchErr)
	if fbErr := s.launchLockedCtx(ctx, bin, set, helperOK, prev); fbErr != nil {
		if errors.Is(fbErr, errStartCancelled) || vpnStopped(fbErr) || vpnLeft(fbErr) {
			return fbErr
		}
		s.alog.Errorf("start core: fallback launch after rollback failed: %v", fbErr)
		return fail(launchErr, model.CoreError)
	}
	// It runs what it was to run when nothing had changed since the last start:
	// then the first try failed for once.
	ran, _ := os.ReadFile(s.runtime)
	same := sameConfig(ran, p.out.YAML)
	if s.running() {
		if onPhone() {
			if renews != nil {
				set = renews.was
			}
			s.tellLocked(set)
		}
		if same {
			s.tookConfig(ran)
		} else {
			s.noteRuns(ran, p.out.YAML, launchErr)
		}
	}
	if same {
		return nil
	}
	if renews != nil {
		renews.refused = launchErr // for renewTUNLocked to say
		return nil
	}
	s.raiseTried(rolledBack(launchErr, withoutCoreLog(launchErr)))
	return nil
}

// tookConfig is for a core that runs config, the one that what is stored makes.
// opMu must be held.
func (s *Service) tookConfig(config []byte) {
	s.noteRuns(config, nil, nil)
	s.dbs.unloaded.Store(false)
	s.Settle(UntilConfigLoaded)
}

// rolledBack says that the core goes on with the config before, for err; raw is
// its text. The same reason is the same case whoever finds it out, the start or
// the app that opens later (adoptedVPNLocked).
func rolledBack(err error, raw string) Notice {
	n := NewNotice(EvRollback, i18n.T("仍在使用上次的配置"), i18n.T("新配置无法启动内核。"))
	n.Raw = raw
	return n.ForCase(messageText(startFailure(err)))
}

// setCoreLocked sets the core's state in Status with its error text ("" for
// none); mu must be held.
func (s *Service) setCoreLocked(st model.CoreState, msg string) {
	s.state.vpnRevoked = false
	s.state.awaited = "" // awaitHelperLocked sets it after this
	s.state.st.Core, s.state.st.CoreError, s.state.st.CoreErrorKind = st, msg, ""
}

// failStartOf is failStart for the start of ctx: a step that fails because
// CancelStart ended the start is no failure, and Status shows none.
func (s *Service) failStartOf(ctx context.Context) func(error, model.CoreState) error {
	return func(err error, st model.CoreState) error {
		if s.startCancelled(ctx) {
			return errStartCancelled
		}
		return s.failStart(err, st)
	}
}

// heldLocked is the end of a start before it did anything, for err of keyHold:
// a core that runs goes on, as does the wait for a helper with which it needs no
// keychain, and one that does not is stopped, which is no failure. opMu must be
// held.
func (s *Service) heldLocked(err error) error {
	if s.running() || s.awaitsHelper() {
		return err
	}
	s.noteHeld()
	s.mu.Lock()
	s.setCoreLocked(model.CoreStopped, "")
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	s.Settle(UntilReconnected)
	s.pushAndroidExternalState()
	return err
}

// failStart records a failed start in Status and returns err.
func (s *Service) failStart(err error, st model.CoreState) error {
	s.mu.Lock()
	s.setCoreLocked(st, err.Error())
	var taken portTakenErr
	if errors.As(err, &taken) {
		s.state.st.CoreErrorKind = model.CoreErrorPort
	}
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	s.Settle(UntilReconnected)
	s.pushAndroidExternalState()
	return err
}

// launchLocked starts bin on the committed runtime config and brings the
// streams up; opMu must be held. startLocked calls it after composing;
// the core switch (cores_switch.go) calls it directly so the new binary
// starts on the very same config without a recompose.
func (s *Service) launchLocked(bin string, set model.Settings, helperOK bool, prev model.CoreState) error {
	return s.launchLockedCtx(s.rootCtx, bin, set, helperOK, prev)
}

// launchLockedCtx is launchLocked for a start that can be cancelled: it then
// returns errStartCancelled, and the core may be up.
func (s *Service) launchLockedCtx(ctx context.Context, bin string, set model.Settings, helperOK bool, prev model.CoreState) error {
	fail := s.failStartOf(ctx)
	if prev == model.CoreRunning {
		s.endProbeRunsFor(endedByReload)
		s.stopStreams()
	}
	useTUN := set.TUN && helperOK
	if useTUN && prev != model.CoreRunning {
		// e.g. at launch with TUN saved on while another client's TUN runs:
		// start as a plain proxy and say why, rather than break the network.
		if err := s.checkOtherTUNCtx(ctx); err != nil {
			useTUN = false
			s.raiseTried(NewNotice(EvTUNFailed, i18n.T("TUN 模式未开启"), "").Because(err))
		}
	}
	runner := s.runnerFor(useTUN)
	var priv *privilegedRunner
	if useTUN && !onPhone() { // a phone's runner is not the helper's
		priv = &privilegedRunner{Runner: runner, wait: helperAnswerWait}
		runner = priv
	}
	s.d.mgr.SetRunner(runner)
	s.applyAndroidAppProxy(set.Android)
	logFile := s.logFile
	if useTUN {
		logFile = s.tunLogFile()
	}
	spec := core.Spec{Bin: bin, WorkDir: s.workDir, Config: s.runtime, Controller: s.ctrlAddr, LogFile: logFile}
	if err := s.takeVPNLocked(ctx); err != nil {
		if err = fail(fmt.Errorf(i18n.T("内核启动失败：%v。可在「日志」中查看详情，或重新启动。"), err), model.CoreError); errors.Is(err, errStartCancelled) {
			return err
		}
		return &vpnNotTaken{err}
	}
	sctx, cancel := s.ctrlCtx(ctx, startTimeout)
	err := s.d.mgr.Start(sctx, spec)
	cancel()
	if err != nil {
		if useTUN && s.startCancelled(ctx) {
			s.noteRootStopped() // the manager took the core down again
			if priv != nil && priv.left != nil {
				return &coreLeftError{priv.left}
			}
		}
		if onPhone() && notForConfig(err) {
			return err // startLockedCtx sees to it
		}
		return fail(startFailed(err), model.CoreError)
	}
	vctx, vcancel := s.ctrlCtx(ctx, ctrlTimeout)
	version, _ := s.d.ctrl.Version(vctx)
	vcancel()
	ids := s.runtimeRuleIDsLocked()

	s.mu.Lock()
	if s.startCancelled(ctx) { // the last moment for it: see CancelStart
		s.mu.Unlock()
		return errStartCancelled
	}
	s.setRunningRulesLocked(ids)
	st := &s.state.st
	s.setCoreLocked(model.CoreRunning, "")
	if version != "" {
		st.CoreVersion = version
	}
	st.StartedAt = s.d.now()
	st.Mode, st.MixedPort, st.AllowLAN = set.Mode, set.MixedPort, set.AllowLAN
	st.TUN = useTUN
	s.state.runningTUN = useTUN
	st.Up, st.Down, st.ProxyUp, st.ProxyDown, st.DirectUp, st.DirectDown = 0, 0, 0, 0, 0, 0
	st.TotalUp, st.TotalDown, st.Memory, st.Connections = 0, 0, 0, 0
	s.state.innerUp, s.state.innerDown = 0, 0
	s.state.innerClosedUp, s.state.innerClosedDown = 0, 0
	s.state.lastTrafficAt = time.Time{}
	s.state.lastConnsAt = time.Time{}
	s.state.historyAt = time.Time{}
	s.state.histCarry = 0
	s.state.pendingGapZeros = 0
	s.state.histSeq = 0
	s.state.lastHistPad = 0
	s.clearPendingSplitsLocked()
	s.hasLastNotify = false
	s.lastTrafficNotify = time.Time{}
	s.state.up, s.state.down, s.state.histAt = nil, nil, nil
	s.setConnsLocked(nil)
	s.state.youDone = false
	s.mu.Unlock()
	s.resetConnTracker()
	s.em.emit(TopicStatus, TopicTraffic, TopicConns)
	s.settleRunning()
	if set.TUN && !helperOK && !onPhone() {
		s.startedWithoutHelper()
	}

	s.syncDNS()
	s.startStreams()
	s.afterConfigChange()
	s.scheduleMainProbe()
	s.goBackground(s.fetchYou)
	s.signalGeoAutoUpdate()
	s.pushAndroidNotification(true)
	s.pushAndroidExternalState()
	s.refreshAndroidBattery()
	return nil
}

// launchFailure is a core that did not start; cause is why, as the core has it.
type launchFailure struct {
	error
	cause error
}

// startFailed is the launchFailure for cause, an error or its text.
func startFailed(cause any) *launchFailure {
	err, ok := cause.(error)
	if !ok {
		err = fmt.Errorf("%v", cause)
	}
	return &launchFailure{fmt.Errorf(i18n.T("内核启动失败：%v。可在「日志」中查看详情，或重新启动。"), err), err}
}

// startFailure is the reason in err, an error of launchLockedCtx.
func startFailure(err error) string {
	if f := (*launchFailure)(nil); errors.As(err, &f) {
		err = f.cause
	}
	return withoutCoreLog(err)
}

// tunLogFile is where the helper-run (root) core logs. The helper only lets
// root write inside the data directory, so the log lives next to the
// runtime config; a link in the log directory keeps it one click away.
func (s *Service) tunLogFile() string {
	p := filepath.Join(s.workDir, "mihomo-tun.log")
	link := filepath.Join(s.opt.LogDir, "mihomo-tun.log")
	if _, err := os.Lstat(link); errors.Is(err, os.ErrNotExist) {
		_ = os.Symlink(p, link) // best effort (may need privileges on Windows)
	}
	return p
}

// noteCoreStopped ends the 检测 runs that began while the core was going
// down (the next one would not know the node they selected), looks up the
// public address that the VPN of a phone was in the way of, and records
// when a helper-run (root) core went away, so the next start waits long
// enough for its TIME_WAIT sockets (portwait.go).
func (s *Service) noteCoreStopped() {
	s.cancelAutoDelayRetry()
	s.endProbeRunsFor(endedByStop)
	s.youWithoutVPN()
	s.mu.Lock()
	helper := s.state.tunRunner
	s.mu.Unlock()
	if helper {
		s.noteRootStopped()
	}
}

// runnerFor picks the exec or helper runner and remembers which one is active.
func (s *Service) runnerFor(tun bool) core.Runner {
	s.mu.Lock()
	s.state.tunRunner = tun
	s.mu.Unlock()
	if tun {
		return s.d.core.HelperRunner()
	}
	return s.d.core.ExecRunner()
}

// StopCore stops the core and turns the system proxy off if Lanflow set it.
func (s *Service) StopCore() error {
	s.wish.Store(wishOff)
	s.stopping.Add(1)
	defer s.stopping.Add(-1)
	s.opMu.Lock()
	defer s.opMu.Unlock()
	defer s.byUser()()
	s.mu.Lock()
	s.resetCrashRecoveryLocked()
	set := copySettings(s.state.settings)
	s.mu.Unlock()
	found := s.foundVPN()
	if err := s.stopLocked(); err != nil || !found {
		return err
	}
	return s.stopFoundVPNLocked(set)
}

// drainParams returns the effective connection drain timings.
func (s *Service) drainParams() (wait, poll, closeTimeout time.Duration) {
	wait = s.drainWait
	if wait <= 0 {
		wait = defaultDrainWait
	}
	poll = s.drainPoll
	if poll <= 0 {
		poll = defaultDrainPoll
	}
	closeTimeout = s.drainCloseTimeout
	if closeTimeout <= 0 {
		closeTimeout = defaultDrainCloseTimeout
	}
	return wait, poll, closeTimeout
}

// drainTotalTimeout returns a bounded total timeout for drainConnectionsLocked.
func (s *Service) drainTotalTimeout(waitForZero bool) time.Duration {
	wait, _, closeTimeout := s.drainParams()
	if waitForZero {
		return wait + closeTimeout + 200*time.Millisecond
	}
	return closeTimeout + 200*time.Millisecond
}

// drainConnectionsLocked gracefully drains active connections before stopping
// the core; opMu must be held. When waitForZero is true (stop/shutdown after
// releasing system proxy), it briefly polls ctrl.Connections until active count
// reaches 0 or drainWait elapses, then issues best-effort CloseAllConnections.
func (s *Service) drainConnectionsLocked(ctx context.Context, waitForZero bool) {
	if s.d.ctrl == nil || !s.d.mgr.Running() {
		return
	}
	wait, poll, closeTimeout := s.drainParams()
	if waitForZero {
		deadline := time.Now().Add(wait)
		for {
			pctx, pcancel := context.WithTimeout(ctx, closeTimeout)
			conns, err := s.d.ctrl.Connections(pctx)
			pcancel()
			if err != nil || len(conns.Connections) == 0 {
				break
			}
			rem := time.Until(deadline)
			if rem <= 0 {
				break
			}
			sleep := poll
			if sleep > rem {
				sleep = rem
			}
			t := time.NewTimer(sleep)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
	}
	cctx, ccancel := context.WithTimeout(ctx, closeTimeout)
	_ = s.d.ctrl.CloseAllConnections(cctx)
	ccancel()
}

// stopLocked stops the core; opMu must be held.
func (s *Service) stopLocked() (err error) {
	defer func() { s.logOp("stop core", err) }()
	s.endProbeRunsFor(endedByStop)
	s.stopStreams()
	s.mu.Lock()
	ours := s.state.weSetProxy
	s.mu.Unlock()
	var proxyErr error
	if ours {
		if proxyErr = s.releaseProxy(); proxyErr == nil {
			s.mu.Lock()
			s.state.weSetProxy = false
			s.state.st.SystemProxy = false
			s.mu.Unlock()
		}
	}
	if proxyErr == nil {
		// Nothing points at the PAC file any more. After a failed release
		// the server stays: the system still fetches the file, whose last
		// resort is DIRECT.
		s.stopPAC()
	}
	drainCtx, drainCancel := context.WithTimeout(context.Background(), s.drainTotalTimeout(true))
	s.drainConnectionsLocked(drainCtx, true)
	drainCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	err = s.stopCoreProcess(ctx)
	cancel()
	if err == nil {
		s.noteCoreStopped()
	}
	s.mu.Lock()
	st := &s.state.st
	s.setCoreLocked(model.CoreStopped, "")
	if err != nil {
		// The core may still run: say so instead of showing it stopped.
		s.setCoreLocked(model.CoreError, fmt.Sprintf(i18n.T("停止内核失败：%v"), err))
	}
	st.TUN = false
	s.state.runningTUN = false
	st.Up, st.Down, st.Memory, st.Connections = 0, 0, 0, 0
	st.ProxyUp, st.ProxyDown, st.DirectUp, st.DirectDown = 0, 0, 0, 0
	s.state.innerUp, s.state.innerDown = 0, 0
	s.state.innerClosedUp, s.state.innerClosedDown = 0, 0
	s.state.lastTrafficAt = time.Time{}
	s.state.lastConnsAt = time.Time{}
	s.state.historyAt = time.Time{}
	s.state.histCarry = 0
	s.state.pendingGapZeros = 0
	s.state.histSeq = 0
	s.state.lastHistPad = 0
	s.state.histAt = nil
	s.clearPendingSplitsLocked()
	s.hasLastNotify = false
	s.lastTrafficNotify = time.Time{}
	s.setConnsLocked(nil)
	s.state.routes = nil
	if s.state.coreBin == "" {
		st.Core = model.CoreMissing
		st.CoreError = coreMissingText(s.state.settings.CorePath, core.ErrNotFound)
	}
	s.mu.Unlock()
	s.resetConnTracker()
	s.em.emit(TopicStatus, TopicConns, TopicExits, TopicProxies)
	s.Settle(UntilReconnected)
	s.releaseDNS()
	s.pushAndroidExternalState()
	if err != nil {
		return fmt.Errorf(i18n.T("停止内核失败：%v"), err)
	}
	if proxyErr != nil {
		return fmt.Errorf(i18n.T("内核已停止，但关闭系统代理失败：%v。请在系统设置中手动关闭代理。"), proxyErr)
	}
	return nil
}

// RestartCore restarts the core, keeping the system proxy as is. For the VPN
// of a phone it is as StartCore.
func (s *Service) RestartCore() error { return s.restartCore(true) }

// restartCore is RestartCore; user says whether the user asks for it.
func (s *Service) restartCore(user bool) error {
	ctx := s.startScope()
	if user {
		s.wish.Store(wishOn)
		ctx = asUserStart(ctx)
		if err := s.needVPN(); err != nil {
			return err
		}
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if user {
		defer s.byUser()()
	}
	if s.startCancelled(ctx) {
		return nil // while it waited: the core was not touched yet
	}
	if !user && (!s.running() || s.stopping.Load() > 0) {
		return nil // the user turned it off meanwhile
	}
	s.mu.Lock()
	s.resetCrashRecoveryLocked()
	s.mu.Unlock()
	if !user {
		if !s.mayStartItself(startAgain) {
			err := s.stopLocked()
			s.mayStartItself(startAgain) // has Status say what for, now that it does not run
			return err
		}
		return s.restartLockedCtx(ctx)
	}
	return s.startedForUser(ctx, s.restartLockedCtx(ctx))
}

// portTakenErr is a start refused because another program holds the mixed
// port (Status.CoreErrorKind).
type portTakenErr struct{ error }

// portTaken explains a mixed port held by another program, naming it
// when it can be learned.
func (s *Service) portTaken(port int) error {
	if s.d.portOwner != nil {
		if owner := portOwnerText(s.d.portOwner(port)); owner != "" {
			return portTakenErr{fmt.Errorf(i18n.T("代理端口 %d 已被其他程序 %s 占用。请在「设置 › 代理」中换一个端口，或先退出占用它的程序"), port, owner)}
		}
	}
	return portTakenError(port)
}

// portTakenError explains a mixed port held by another program.
func portTakenError(port int) error {
	return portTakenErr{fmt.Errorf(i18n.T("代理端口 %d 已被其他程序占用（可能是另一款代理软件）。请在「设置 › 代理」中换一个端口，或先退出占用它的程序"), port)}
}

// ensureStarted starts the core unless it is already running (or starting
// through another operation, which holds opMu). Unlike StartCore it never
// restarts a running core, so the launch-time auto start cannot race with
// e.g. the first subscription import and bounce the core.
func (s *Service) ensureStarted() error {
	ctx := s.startScope()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.running() || s.startCancelled(ctx) {
		return nil
	}
	return s.startLockedCtx(ctx)
}

// restartLocked stops (without touching the system proxy) and starts again.
// When the start fails the core stays down, so the system proxy and DNS
// are let go as after a crash (coreGoneCleanupLocked) rather than left
// pointing at a core that is not there; the error says so. Like startLocked
// it returns nil without a running core when CancelStart ended it.
func (s *Service) restartLocked() error { return s.restartLockedCtx(s.startScope()) }

// restartLockedCtx is restartLocked for a restart requested earlier
// (startScope).
func (s *Service) restartLockedCtx(ctx context.Context) (err error) {
	defer func() {
		if err != nil || s.running() {
			s.logOp("restart core", err)
		}
	}()
	if s.running() && !s.goesWithHelper() && !s.helperLost() || s.awaitsHelper() {
		if err := s.keyHold(ctx); err != nil {
			return err // before what runs is stopped, or the wait ends
		}
	}
	s.endProbeRunsFor(endedByReload)
	s.stopStreams()
	drainCtx, drainCancel := context.WithTimeout(context.Background(), s.drainTotalTimeout(false))
	s.drainConnectionsLocked(drainCtx, false)
	drainCancel()
	if renewalOf(ctx) != nil && !s.d.mgr.Running() {
		return nil // stopped meanwhile: handleCrash is next
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	serr := s.stopCoreProcess(stopCtx)
	cancel()
	if s.helperLost() {
		// Its core went with it, or is ended by the next one: the start waits
		// for its port, and does without TUN.
		if serr != nil {
			s.alog.Infof("the helper is gone, with the core to stop: %v", serr)
		}
		s.helperWent()
		serr = nil
	}
	if serr == nil {
		s.noteCoreStopped()
	}
	if serr != nil {
		// The old core may still own the TUN, sockets and DNS. Do not
		// replace its runner or start a second core over it.
		return s.failStart(stopFailed(serr), model.CoreError)
	}
	s.mu.Lock()
	s.state.st.Core = model.CoreStopped
	s.mu.Unlock()
	if err = s.startLockedCtx(ctx); err == nil {
		return nil
	}
	return s.leftDownLocked(err)
}

// leftDownLocked lets go of the system proxy, TUN and DNS after a core that was
// stopped for another one did not come back, for err, and returns that with
// what became of the system proxy. opMu must be held.
func (s *Service) leftDownLocked(err error) error {
	s.mu.Lock()
	s.state.st.Up, s.state.st.Down, s.state.st.Connections = 0, 0, 0
	s.setConnsLocked(nil)
	s.state.routes = nil
	s.mu.Unlock()
	s.em.emit(TopicConns, TopicExits)
	switch g := s.coreGoneCleanupLocked(); {
	case !g.ours:
		return err
	case g.proxyErr != nil:
		return fmt.Errorf(i18n.T("%w。关闭系统代理失败（%v），请在系统设置中手动关闭代理。"), err, g.proxyErr)
	default:
		return fmt.Errorf(i18n.T("%w。系统代理已关闭，内核恢复后请重新打开。"), err)
	}
}

// coreGone is what coreGoneCleanupLocked found and did.
type coreGone struct {
	ours     bool  // Lanflow had set the system proxy
	helper   bool  // the core that went away ran through the helper, even with TUN off
	tun      bool  // it had TUN on
	proxyErr error // the system proxy could not be released: it still points at the core
}

// coreGoneCleanupLocked lets go of everything that points the system at a
// core that is gone (a crash, a restart whose start failed), so the user
// is not left without network: the system proxy Lanflow set is released,
// TUN is marked off and the system DNS put back. A proxy that cannot be
// released stays Lanflow's (weSetProxy), is logged and reported in the
// result. opMu must be held.
func (s *Service) coreGoneCleanupLocked() coreGone {
	s.mu.Lock()
	g := coreGone{ours: s.state.weSetProxy, helper: s.state.tunRunner, tun: s.state.runningTUN}
	s.state.runningTUN = false
	s.state.st.TUN = false
	s.mu.Unlock()
	if g.ours {
		if g.proxyErr = s.releaseProxy(); g.proxyErr == nil {
			s.mu.Lock()
			s.state.weSetProxy = false
			s.state.st.SystemProxy = false
			s.mu.Unlock()
			s.stopPAC()
		} else {
			s.alog.Errorf("the core is gone and the system proxy could not be restored: %v", g.proxyErr)
		}
	}
	s.em.emit(TopicStatus)
	s.releaseDNS() // a later start sets it again when TUN comes back
	return g
}

// reloadLocked recomposes, validates and hot-reloads the running core.
// When the core is not running nothing happens: the next start composes
// afresh. On failure the previous runtime file stays in place.
func (s *Service) reloadLocked() error { return s.reloadForLocked(false) }

// reloadForLocked is reloadLocked; itself: prepared.itself.
func (s *Service) reloadForLocked(itself bool) error {
	if !s.running() {
		return nil
	}
	p, err := s.prepare(composeArgs{itself: itself})
	if err != nil {
		s.logOp("reload config", err)
		return err
	}
	return s.reloadPrepared(p)
}

// reloadPath is the file the running core is told to reload: runtime.yaml,
// or, when the helper runs the core, the copy the helper makes of it in
// its own work directory (that core loads nothing outside it, and the
// helper checks the config on the way in).
func (s *Service) reloadPath(ctx context.Context) (string, error) {
	s.mu.Lock()
	tun := s.state.tunRunner
	s.mu.Unlock()
	// On a phone the core always runs in the system VPN, whatever the TUN
	// setting says, and the tunnel rewrites its config (tun.file-descriptor
	// and the rest): every reload goes through the tunnel's runner.
	if !tun && !onPhone() {
		return s.runtime, nil
	}
	st, ok := s.d.core.HelperRunner().(core.ConfigStager)
	if !ok {
		return s.runtime, nil
	}
	path, err := st.StageConfig(ctx, core.Spec{WorkDir: s.workDir, Config: s.runtime})
	if errors.Is(err, core.ErrStageUnsupported) {
		// The core was started by a helper from before this (taken over
		// after an upgrade, until the helper is reinstalled): it runs on
		// runtime.yaml itself.
		return s.runtime, nil
	}
	return path, err
}

// reloadPrepared commits an already validated config and hot-reloads the
// running core with it, so a caller that validated a change before storing
// it (subscription switch, update, edit) does not validate it twice; opMu
// must be held and p must compose what the store now says. A stopped core
// only drops p: the next start composes afresh.
func (s *Service) reloadPrepared(p prepared) error {
	return s.reloadPreparedChecked(p, nil)
}

// check, when present, verifies a runtime change that the core can reject
// without failing the reload request. A failed check reloads the restored
// config as well as restoring it on disk. restoring tells check to verify
// the previous runtime after rollback instead of the requested change.
//
// A core that did not answer (reloadRefused) may have taken the config all
// the same: Mihomo switches the rules first and then downloads what is
// missing, which may outlast the request. Which rules are the custom ones is
// then not known until the next load. Without check it is not told to load
// the restored config: what was patched into the core since that file was
// written (mode, ports, LAN access, log level) is not in it, so the core
// would go back to an old port the system proxy no longer points at.
//
// On a phone a config that the VPN has no fitting TUN for starts the VPN again
// (renewTUNLocked), composed of what is stored: callers store before this.
func (s *Service) reloadPreparedChecked(p prepared, check func(ctx context.Context, restoring bool) error) (err error) {
	if !s.running() || p.last { // what runs is what p says
		p.discard()
		return nil
	}
	if p.held != nil {
		p.discard()
		return p.held
	}
	if runs, _ := os.ReadFile(s.runtime); !s.keepsTUN(runs, p.out.YAML) {
		p.discard()
		return s.renewTUNLocked(p)
	}
	defer func() { s.logOp("reload config", err) }()
	s.mu.Lock()
	prevHash := s.state.runtimeHash
	prevHas := s.state.hasRuntime
	prevDNS := s.state.runtimeDNS
	prevIcons := s.state.groupIcons
	prevDialers := s.state.dialers
	prevIDs := s.state.ruleIDs
	s.mu.Unlock()
	prevMaps := s.loadRuleMapsLocked()
	if err := s.commit(p); err != nil {
		return err
	}
	s.mu.Lock()
	s.holdRuleFetchesLocked()
	s.mu.Unlock()
	ids := prevIDs // of what the core runs when this fails; nil: not known
	ctx, cancel := s.svcCtx(ctrlTimeout * 2)
	path, err := s.reloadPath(ctx)
	attempted, refused := err == nil, false
	if err == nil {
		if err = s.reloadCore(ctx, path); err == nil {
			ids = p.ids
			s.setRunningRules(p.ids)
		} else if refused = reloadRefused(err); !refused {
			ids = nil
		}
	}
	if err == nil && check != nil {
		err = check(ctx, false)
	}
	cancel()
	if err != nil {
		var restoreErr error
		s.mu.Lock()
		s.holdRuleFetchesLocked()
		s.mu.Unlock()
		rerr := s.rollback()
		if rerr == nil {
			s.restoreRuleMapsLocked(prevMaps)
		}
		if rerr != nil {
			restoreErr = rerr
			s.alog.Errorf("reload config: %v", rerr)
		} else if (path != "" && path != s.runtime) || (check != nil && attempted) {
			// The helper's copy is now the config the core refused, and it
			// is the file that core reads when it is told to reload its own
			// config: stage the restored one again.
			rctx, rcancel := s.svcCtx(ctrlTimeout)
			restored, serr := s.reloadPath(rctx)
			if serr != nil {
				restoreErr = serr
				s.alog.Warnf("reload config: restore the helper's copy: %v", serr)
			} else if check != nil && attempted {
				restoreErr = s.reloadCore(rctx, restored)
				switch {
				case restoreErr == nil:
					if ids = prevIDs; ids == nil { // not known since an earlier failure
						ids = s.runtimeRuleIDsLocked()
					}
					restoreErr = check(rctx, true)
				case !refused && !reloadRefused(restoreErr):
					ids = nil // either config
				}
			}
			rcancel()
		}
		s.mu.Lock()
		s.state.runtimeHash, s.state.hasRuntime, s.state.runtimeLines = prevHash, prevHas, nil
		s.state.runtimeDNS, s.state.groupIcons = prevDNS, prevIcons
		s.state.dialers = prevDialers
		s.setRunningRulesLocked(ids)
		s.mu.Unlock()
		if restoreErr != nil {
			return fmt.Errorf(i18n.T("内核重新加载配置失败：%v；恢复运行配置也失败：%v。请重新启动内核。"), err, restoreErr)
		}
		err = fmt.Errorf(i18n.T("内核重新加载配置失败：%v。仍在使用之前的配置。"), err)
		if refused {
			return &configRefused{err}
		}
		return err
	}
	s.mu.Lock()
	set := s.state.settings
	st := &s.state.st
	st.Mode, st.MixedPort, st.AllowLAN = set.Mode, set.MixedPort, set.AllowLAN
	st.TUN = s.composesTUNLocked(set) && s.state.tunRunner
	s.state.runningTUN = st.TUN
	s.mu.Unlock()
	s.endProbeRunsFor(endedByReload) // those that began since the reload: they read the old mode
	s.em.emit(TopicStatus)
	s.settleRunning()
	s.tookConfig(p.out.YAML)
	s.ranLocked(p)
	s.syncDNS()
	s.afterConfigChange()
	return nil
}

// configRefused is a reload that the core refused: it goes on with the config
// it had, and would refuse this one after a restart just as well.
type configRefused struct{ error }

func (e *configRefused) Unwrap() error { return e.error }

// reloadCore makes the running core read the config at path; every hot
// reload goes through it. A reload resets what the probe group selects, so
// it ends the 检测 runs, and again those that began while it was going on.
func (s *Service) reloadCore(ctx context.Context, path string) error {
	s.endProbeRunsFor(endedByReload)
	defer s.endProbeRunsFor(endedByReload)
	return s.d.ctrl.ReloadConfig(ctx, path)
}

// reloadRefused reports whether err is the core's own answer to a reload, a
// refusal: it goes on with the config it had. After any other failure (no
// answer in time, a broken connection) which config it runs is not known.
func reloadRefused(err error) bool {
	var ce *controller.Error
	return errors.As(err, &ce) && ce.Status != 0
}

// afterConfigChange refreshes everything the controller reports after a
// start or reload.
func (s *Service) afterConfigChange() {
	s.refreshProxies()
	s.restoreSelections()
	s.pruneExits()
	s.refreshRules()
	s.refreshProviders()
	s.rebuildRoutes()
	s.captureAfterReload()   // capture.go
	s.coexistAfterConfig()   // coexist.go
	s.tailscaleAfterConfig() // tailscale_builtin.go
	// Mihomo opens its REST controller socket before finishing provider
	// initialization, so an immediate GET /proxies after a fast startup can
	// temporarily return zero groups. Retry briefly in the background so
	// groups populate as soon as Mihomo finishes applying its config.
	if s.running() && !s.hasProxyGroups() {
		s.goBackground(s.retryInitialProxies)
	} else if s.running() {
		s.scheduleAutoDelayCheck("startup")
	}
}

func (s *Service) hasProxyGroups() bool {
	s.mu.Lock()
	n := len(s.state.proxies.Groups)
	s.mu.Unlock()
	return n > 0
}

func (s *Service) retryInitialProxies() {
	delays := [...]time.Duration{
		50 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		500 * time.Millisecond,
	}
	for _, d := range delays {
		t := time.NewTimer(d)
		select {
		case <-s.rootCtx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		if !s.running() || s.hasProxyGroups() {
			return
		}
		s.refreshProxies()
		if s.hasProxyGroups() {
			s.restoreSelections()
			s.pruneExits()
			s.refreshRules()
			s.refreshProviders()
			s.rebuildRoutes()
			s.scheduleAutoDelayCheck("startup")
			return
		}
	}
}

func (s *Service) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.st.Core == model.CoreRunning
}

// ---- crash handling ----

// watchCrashes handles unexpected exits: the system proxy is turned off at
// once (so the user is not left without network), one automatic restart is
// attempted, and the UI is told what happened.
func (s *Service) watchCrashes() {
	ch := s.d.mgr.Crashes()
	if ch == nil {
		return
	}
	for {
		select {
		case <-s.rootCtx.Done():
			return
		case err, ok := <-ch:
			if !ok {
				return
			}
			s.handleCrash(err)
		}
	}
}

// resetCrashRecoveryLocked cancels any pending exponential-backoff crash retry
// and resets the crash attempt counter; mu must be held.
func (s *Service) resetCrashRecoveryLocked() {
	s.state.crashGen++
	s.forgetRestartsLocked()
	if s.state.crashTimer != nil {
		s.state.crashTimer.Stop()
		s.state.crashTimer = nil
	}
}

// forgetRestartsLocked has countRestart count anew, and leaves a restart that
// is still to come; mu must be held.
func (s *Service) forgetRestartsLocked() {
	s.state.crashAttempts = 0
	s.state.crashWindowStart = time.Time{}
}

// crashBackoffDelay computes min(base << attempt, max) for crash recovery retries.
func (s *Service) crashBackoffDelay(attempt int) time.Duration {
	base := s.crashBase
	if base <= 0 {
		base = crashBackoffBase
	}
	maxD := s.crashMax
	if maxD <= 0 {
		maxD = crashBackoffMax
	}
	if attempt <= 0 {
		if base > maxD {
			return maxD
		}
		return base
	}
	shift := attempt
	if shift > 10 {
		shift = 10
	}
	d := base << shift
	if d > maxD || d <= 0 {
		d = maxD
	}
	return d
}

func (s *Service) maxRestarts() int {
	if s.crashMaxTries > 0 {
		return s.crashMaxTries
	}
	return crashMaxAttempts
}

// countRestart counts a restart that nobody asked for: attempt are the ones
// before it within the window, and ok is false when those are too many, which
// ends them until the user starts the core or has it use TUN again. startedAt
// is since when the core that ended ran, which starts the count anew when it
// was long; zero when that says nothing. It also cancels a restart that is
// still to come.
func (s *Service) countRestart(startedAt, now time.Time) (attempt int, ok bool) {
	win := s.crashWin
	if win <= 0 {
		win = crashWindow
	}
	healthy := s.crashHealthyAfter
	if healthy <= 0 {
		healthy = crashHealthyReset
	}
	maxAttempts := s.maxRestarts()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.crashWindowStart.IsZero() ||
		now.Sub(s.state.crashWindowStart) >= win ||
		(!startedAt.IsZero() && now.Sub(startedAt) >= healthy) ||
		(s.state.crashAttempts > 0 && s.state.lastAutoStart.IsZero()) {
		s.state.crashAttempts = 0
		s.state.crashWindowStart = now
	}
	attempt = s.state.crashAttempts
	if attempt >= maxAttempts {
		if s.state.crashTimer != nil {
			s.state.crashTimer.Stop()
			s.state.crashTimer = nil
		}
		s.alog.Errorf("the core was restarted %d times within %s; circuit breaker tripped, pausing auto-restart", attempt, win)
		return attempt, false
	}
	s.state.crashAttempts++
	s.state.lastAutoStart = now
	s.state.crashGen++
	if s.state.crashTimer != nil {
		s.state.crashTimer.Stop()
		s.state.crashTimer = nil
	}
	return attempt, true
}

func (s *Service) handleCrash(cause error) {
	msg := i18n.T("内核意外退出")
	if cause != nil {
		msg = fmt.Sprintf(i18n.T("内核意外退出：%v"), cause)
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.d.mgr.Running() {
		// The report is stale or a duplicate: the operation that held opMu
		// while the core exited has started it again since (a restart, a
		// TUN switch), or the same exit was already handled through the
		// other path (watchCrashes and the wake recheck both report it).
		// The manager marks itself stopped before it reports an exit, so a
		// running manager means this report is not about the current core.
		s.alog.Infof("ignored a stale core exit report, the core is running: %v", cause)
		return
	}
	s.mu.Lock()
	if s.state.st.Core != model.CoreRunning && s.state.st.Core != model.CoreStarting {
		s.mu.Unlock()
		return // a stop we requested raced with the exit report
	}
	s.mu.Unlock()
	if s.goesWithHelper() {
		s.alog.Infof("the core went with the helper: %v", cause)
		return
	}
	if vpnStopped(cause) {
		s.handleExternalStopLocked(cause)
		return
	}
	if s.vpnLeftLocked(cause) {
		return
	}
	// One that may run on without the helper is stopped first, below; and a
	// helper that ended with its core is waited for, as TUN is.
	withHelper := errors.Is(cause, core.ErrStateUnknown) ||
		!errors.Is(cause, helper.ErrNotRunning) && s.wantsTUN() && s.helperLost()
	if withHelper = withHelper && s.d.stray != nil && !onPhone(); !withHelper && !s.mayStartItself(startAgain) {
		s.handleExternalStopLocked(cause)
		return
	}
	s.noteInterruption()
	s.endProbeRunsFor(endedByStop)
	s.stopStreams()
	s.mu.Lock()
	startedAt := s.state.st.StartedAt
	now := s.d.now()
	s.setCoreLocked(model.CoreError, msg)
	s.state.st.Up, s.state.st.Down, s.state.st.Connections = 0, 0, 0
	s.setConnsLocked(nil)
	s.state.routes = nil
	s.mu.Unlock()
	s.em.emit(TopicStatus, TopicConns, TopicExits)
	s.recordCoreExit(cause)

	g := s.coreGoneCleanupLocked() // the restart below sets the DNS again when TUN comes back
	if g.helper {
		s.noteRootStopped()
	}
	unknown := errors.Is(cause, core.ErrStateUnknown)
	if !unknown && g.helper && !errors.Is(cause, helper.ErrNotRunning) {
		unknown = s.helperLost() // the core said that it ends, and the helper with it
	}
	if unknown && s.d.stray != nil {
		// The helper went silent: the core may well still run and hold
		// its ports, which would fail the restart below.
		sctx, scancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := s.stopLostCore(sctx, g)
		scancel()
		if errors.Is(err, helper.ErrNotRunning) {
			s.helperWent()
			if !s.wantsTUN() {
				err = nil // it is not needed
			}
		}
		if err != nil {
			if _, ok := s.countRestart(startedAt, now); !ok {
				s.crashedCircuitOpenLocked(cause, msg, g)
				return
			}
			// Still silent, so the core cannot be stopped either: a start
			// now would find its ports held and blame another program.
			// Wait for the helper instead.
			s.alog.Warnf("stop the core of unknown state: %v; restarting once the helper answers", err)
			s.awaitHelperLocked(msg, err, g)
			return
		}
		if g.helper {
			s.noteRootStopped()
		}
	}
	if s.rootCtx.Err() != nil {
		s.crashedLocked(cause, msg, g)
		return
	}

	attempt, ok := s.countRestart(startedAt, now)
	if !ok {
		s.crashedCircuitOpenLocked(cause, msg, g)
		return
	}
	s.mu.Lock()
	gen := s.state.crashGen
	s.mu.Unlock()
	s.tellRestarting()

	// Attempt 0 (first crash after a healthy run or fresh window) restarts
	// immediately unless tests force delayed first attempt. Subsequent crashes
	// within the window back off asynchronously without holding opMu.
	if attempt == 0 && !s.crashDelayFirst {
		if s.crashBackoffHook != nil {
			s.crashBackoffHook(attempt, 0)
		}
		if s.restartAfterCrashLocked(g) {
			return
		}
		s.crashedLocked(cause, msg, g)
		return
	}

	delay := s.crashBackoffDelay(attempt)
	if s.crashBackoffHook != nil {
		s.crashBackoffHook(attempt, delay)
	}
	s.alog.Warnf("core crashed (%d/%d in window); scheduling restart in %s", attempt+1, s.maxRestarts(), delay)
	s.mu.Lock()
	s.setCoreLocked(model.CoreError, msg)
	timer := s.afterFunc(delay, func() {
		s.runScheduledCrashRestart(gen, cause, msg, g)
	})
	s.state.crashTimer = timer
	s.mu.Unlock()
	s.em.emit(TopicStatus)
}

// runScheduledCrashRestart runs an asynchronous backoff restart scheduled by
// handleCrash. It verifies crashGen and running state under opMu so manual
// Start/Stop/Restart/Shutdown cleanly cancels pending retries.
func (s *Service) runScheduledCrashRestart(gen uint64, cause error, msg string, g coreGone) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.rootCtx.Err() != nil || s.d.mgr.Running() {
		return
	}
	s.mu.Lock()
	if s.state.crashGen != gen {
		s.mu.Unlock()
		return
	}
	s.state.crashTimer = nil
	s.mu.Unlock()
	if !s.mayStartItself(startAgain) { // meanwhile
		s.handleExternalStopLocked(cause)
		return
	}
	if s.restartAfterCrashLocked(g) {
		return
	}
	s.crashedLocked(cause, msg, g)
}

// crashedCircuitOpenLocked leaves the core in the error state after the crash
// circuit breaker trips and tells the user automatic restarts are paused.
func (s *Service) crashedCircuitOpenLocked(cause error, msg string, g coreGone) {
	s.mu.Lock()
	s.setCoreLocked(model.CoreError, msg)
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	s.tellConnDown(i18n.T("内核连续退出，已停止自动重启。"), untold(cause), g)
}

// handleExternalStopLocked transitions the service cleanly to CoreStopped
// after the user stopped the VPN from an external control (notification,
// Quick Settings tile, or widget), the system revoked VPN permission, or the
// core may not come back by itself (mayStartItself).
// opMu must be held.
func (s *Service) handleExternalStopLocked(cause error) {
	if g := s.coreDownLocked(); g.helper {
		s.noteRootStopped()
	}
	s.mu.Lock()
	s.state.vpnRevoked = errors.Is(cause, core.ErrVPNRevoked)
	s.mu.Unlock()
	s.em.emit(TopicStatus, TopicConns, TopicExits, TopicProxies)
	s.alog.Infof("core stopped externally: %v", cause)
	s.pushAndroidExternalState()
}

// coreDownLocked makes Status say CoreStopped, with no error, for a core that
// is down on the user's request though not through StopCore, and lets go of
// what pointed the system at it. The caller emits. opMu must be held.
func (s *Service) coreDownLocked() coreGone {
	s.endProbeRunsFor(endedByStop)
	s.youWithoutVPN()
	s.stopStreams()
	s.mu.Lock()
	st := &s.state.st
	s.setCoreLocked(model.CoreStopped, "")
	st.TUN = false
	s.state.runningTUN = false
	st.Up, st.Down, st.Memory, st.Connections = 0, 0, 0, 0
	st.ProxyUp, st.ProxyDown, st.DirectUp, st.DirectDown = 0, 0, 0, 0
	s.state.innerUp, s.state.innerDown = 0, 0
	s.state.innerClosedUp, s.state.innerClosedDown = 0, 0
	s.state.lastTrafficAt = time.Time{}
	s.state.lastConnsAt = time.Time{}
	s.state.historyAt = time.Time{}
	s.state.histCarry = 0
	s.state.pendingGapZeros = 0
	s.state.histSeq = 0
	s.state.lastHistPad = 0
	s.state.histAt = nil
	s.clearPendingSplitsLocked()
	s.hasLastNotify = false
	s.lastTrafficNotify = time.Time{}
	s.setConnsLocked(nil)
	s.state.routes = nil
	if s.state.coreBin == "" {
		st.Core = model.CoreMissing
		st.CoreError = coreMissingText(s.state.settings.CorePath, core.ErrNotFound)
	}
	s.mu.Unlock()
	s.resetConnTracker()
	s.Settle(UntilReconnected)
	return s.coreGoneCleanupLocked()
}

// restartAfterCrashLocked starts the core again after it went away and
// says so; false when the start failed. A start the user cancelled is left
// at that, as is one that waits for the keychain: the core stays stopped. opMu
// must be held.
func (s *Service) restartAfterCrashLocked(g coreGone) bool {
	ctx := s.startScope()
	if err := s.startLockedCtx(ctx); err != nil {
		return s.heldDownLocked(err)
	}
	if !s.running() {
		return true
	}
	s.mu.Lock()
	tun := s.state.runningTUN
	s.mu.Unlock()
	if tun || !g.tun { // else it is told what is missing (startedWithoutHelper)
		s.tellRecovered()
	}
	if g.ours {
		if err := s.setSystemProxyLocked(ctx, true); err != nil {
			s.Raise(NewNotice(EvProxyLost, i18n.T("系统代理没有重新打开"), i18n.T("应用的流量不再经过 Lanflow。")).Because(err))
		}
	}
	return true
}

// crashedLocked leaves the core in the error state and tells the user.
func (s *Service) crashedLocked(cause error, msg string, g coreGone) {
	s.mu.Lock()
	s.setCoreLocked(model.CoreError, msg)
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	s.pushAndroidExternalState()
	s.tellConnDown(i18n.T("内核意外退出，重新启动失败。"), untold(cause), g)
}

// How long and how often a silent helper is asked again (tests shorten).
var (
	helperRecoverEvery  = 5 * time.Second
	helperRecoverWindow = 10 * time.Minute
	// helperBackEvery is how often one that refuses is looked for: most often
	// the system starts it again (launchd at once or after 10 s, Windows after
	// 5 s).
	helperBackEvery = time.Second
	// helperGoneAfter is when the core is started without one that refuses all
	// the while: it may have been removed (by a Lanflow that has ended since,
	// say).
	helperGoneAfter = 20 * time.Second
)

// awaitHelperLocked handles a core of unknown state that could not be
// stopped because the helper still does not answer (a starved machine;
// the helper and the core it runs stall together). It tells the user and
// keeps asking the helper to stop the core; once that works the core is
// started again, or without the helper when that is gone (helperGoneAfter), or
// not needed any more. It gives up when the user starts or stops the core
// meanwhile, but not for a start that the keychain held back, or after
// helperRecoverWindow. opMu must be held.
func (s *Service) awaitHelperLocked(msg string, cause error, g coreGone) {
	s.tellHelperSilent(cause, g)
	s.mu.Lock()
	s.state.awaited = msg
	s.mu.Unlock()
	deadline := time.Now().Add(helperRecoverWindow)
	s.goBackground(func() {
		answered := time.Now() // or was slow to
		refuses := errors.Is(cause, helper.ErrNotRunning)
		for {
			every := helperRecoverEvery
			if refuses {
				every = min(every, helperBackEvery)
			}
			select {
			case <-s.rootCtx.Done():
				return
			case <-time.After(every):
			}
			ctx, cancel := s.svcCtx(5 * time.Second)
			refuses = g.helper && !s.helperThere(ctx)
			cancel()
			if !refuses {
				answered = time.Now()
			}
			gone := refuses && (time.Since(answered) > helperGoneAfter || !s.wantsTUN())
			if s.recoverFromSilentHelper(msg, cause, g, gone) {
				return
			}
			if time.Now().After(deadline) {
				s.alog.Warnf("the helper did not answer for %s; the core stays stopped", helperRecoverWindow)
				s.giveUpOnHelper(msg, cause, g)
				return
			}
		}
	})
}

// waitsForHelper reports whether the core is still down as awaitHelperLocked
// left it: neither started nor stopped by the user meanwhile.
func (s *Service) waitsForHelper(msg string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.st.Core == model.CoreError && s.state.st.CoreError == msg && !s.d.mgr.Running()
}

// awaitsHelper reports whether awaitHelperLocked waits. Never call with mu held.
func (s *Service) awaitsHelper() bool {
	s.mu.Lock()
	msg := s.state.awaited
	s.mu.Unlock()
	return msg != "" && s.waitsForHelper(msg)
}

// endAwaitLocked is the end of awaitHelperLocked's wait. opMu must be held.
func (s *Service) endAwaitLocked() {
	s.mu.Lock()
	s.state.awaited = ""
	s.mu.Unlock()
}

// giveUpOnHelper says that the core stays down, instead of that it is
// started again once the helper answers.
func (s *Service) giveUpOnHelper(msg string, cause error, g coreGone) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.rootCtx.Err() != nil {
		return
	}
	s.Settle(UntilHelperAnswers)
	if !s.waitsForHelper(msg) {
		return
	}
	s.endAwaitLocked()
	s.tellConnDown(i18n.T("内核意外退出，重新启动失败。"), cause, g)
}

// stopLostCore stops a core of unknown state. A helper that refuses to be
// connected to has stopped nothing, whatever stray.Stop says of it: that is
// helper.ErrNotRunning.
func (s *Service) stopLostCore(ctx context.Context, g coreGone) error {
	err := s.d.stray.Stop(ctx, s.workDir, g.helper)
	if err == nil && g.helper && !s.helperThere(ctx) {
		return helper.ErrNotRunning
	}
	return err
}

// recoverFromSilentHelper is one attempt of awaitHelperLocked; true when
// there is nothing left to try. gone says that there is no helper any more.
func (s *Service) recoverFromSilentHelper(msg string, cause error, g coreGone, gone bool) bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.rootCtx.Err() != nil {
		return true
	}
	if !s.waitsForHelper(msg) {
		s.Settle(UntilHelperAnswers) // nothing reconnects by itself any more
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := s.stopLostCore(ctx, g)
	cancel()
	if err != nil && !gone {
		return false
	}
	if err != nil {
		s.helperWent()
	}
	s.endAwaitLocked()
	s.Settle(UntilHelperAnswers)
	s.alog.Infof("starting the core of unknown state again (the helper is gone: %v)", gone)
	if g.helper {
		s.noteRootStopped()
	}
	if !s.mayStartItself(startAgain) {
		s.handleExternalStopLocked(cause)
		return true
	}
	if !s.restartAfterCrashLocked(g) {
		s.crashedLocked(cause, msg, g)
	}
	return true
}
