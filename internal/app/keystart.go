package app

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/fsx"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// Starts of the core while the keychain waits for the user
// (specs/permission-on-use/spec.md §3.1): the key of the sealed passwords is
// there, and Lanflow may not read it yet.
//
//   - A configuration without any of them starts as ever.
//   - When everything it is made of is as it was when runtime.yaml was
//     written, that file runs once more: it has the passwords. What it was
//     made of is kept beside it (runtimeInputs).
//   - Otherwise the core does not start, with no failure: the connection card
//     says what it waits for (Status.NeedsKeychain), and a start that the user
//     asks for is an AuthError.
//
// A key that is lost or damaged is nothing to allow: vaultlock.go then.

// keyWanted is why the sealed values cannot be read, when the user can change
// that: an AuthError while the keychain is to be allowed. nil: nothing is
// sealed, or there is no key that could open it, whatever else the keychain
// refuses. It stays until the key is in use (unlock): what asks the user goes on
// after that.
func (s *Service) keyWanted() error {
	k, ok := s.d.perms[perm.Keychain].(*keychainItem)
	if !ok || !s.locked.Load() || s.localVault() != nil {
		return nil
	}
	a := &s.perms
	a.mu.Lock()
	st := a.states[perm.Keychain].state
	a.mu.Unlock()
	if k.opened() != nil {
		st = perm.NotAsked
	} else if s.keyLost() {
		return nil // what is to be allowed is another entry
	}
	if !st.UserCanGive() {
		return nil
	}
	title, _ := s.permissionText(perm.Keychain)
	return &AuthError{Permission: perm.Keychain, State: st, title: title}
}

// usesSealed reports whether in has something that could not be read.
func usesSealed(in profile.Input) bool {
	auth := in.Advanced.Authentication
	return len(in.LockedNodes) > 0 || len(auth) == 1 && strings.HasPrefix(auth[0], lockedAuthUser)
}

// waitsForKey is Status.NeedsKeychain.
func (s *Service) waitsForKey() bool {
	s.mu.RLock()
	held := s.state.keyHeld && s.state.st.Core == model.CoreStopped
	auth := s.state.settings.Advanced.Authentication
	s.mu.RUnlock()
	if !held || s.keyWanted() == nil {
		return false
	}
	return s.lacksSealed(auth)
}

// lacksSealed reports whether something that the core needs, or auth, its
// authentication, cannot be read: the user may have entered it again.
func (s *Service) lacksSealed(auth []string) bool {
	s.mu.RLock()
	sealed := len(s.lockedAuth.sealed) > 0
	s.mu.RUnlock()
	if len(auth) == 0 && sealed {
		return true
	}
	_, locked := s.usableNodes(s.d.store.ManualNodes())
	return len(locked) > 0
}

// keyHold is keyWanted while the core cannot start for it: it needs a sealed
// value, and what ran last is not what it is to run. A core that runs counts as
// stopped already: the helper is asked anew whether it takes the next one.
func (s *Service) keyHold(ctx context.Context) error {
	if s.keyWanted() == nil {
		return nil
	}
	s.mu.Lock()
	tun, bin := s.state.settings.TUN, s.state.coreBin
	s.mu.Unlock()
	if bin == "" {
		return nil // a start says what is wrong with it
	}
	return s.keyHoldFor(tun && s.helperTakes(ctx, bin))
}

// keyHoldFor is keyHold for a start with TUN on or off.
func (s *Service) keyHoldFor(tun bool) error {
	want := s.keyWanted()
	if want == nil {
		return nil
	}
	in, _, err := s.buildInput(composeArgs{tun: &tun})
	if err != nil || !usesSealed(in) {
		return nil // as above
	}
	in.SkipLines = true
	out, err := s.d.prof.Compose(in)
	if err != nil {
		return want // what ran last was composed of something else
	}
	s.mu.Lock()
	set := copySettings(s.state.settings)
	s.mu.Unlock()
	if _, _, ok := s.runtimeFits(in, inputsOf(in, set), composeArgs{}, out.YAML); ok {
		return nil
	}
	return want
}

// lookHeldAgain ends the wait that Status tells of when what the core is to run
// has become what ran last again.
func (s *Service) lookHeldAgain() {
	s.mu.Lock()
	held := s.state.keyHeld && s.state.st.Core == model.CoreStopped
	tun := s.state.settings.TUN && s.state.helperOK
	s.mu.Unlock()
	if !held || s.keyHoldFor(tun) != nil {
		return
	}
	s.mu.Lock()
	s.state.keyHeld = false
	s.mu.Unlock()
	s.em.emit(TopicStatus)
}

// noteHeld has Status say that the core waits for the keychain; one that runs
// does not.
func (s *Service) noteHeld() {
	if s.d.mgr.Running() {
		return
	}
	s.mu.Lock()
	s.state.keyHeld = true
	s.mu.Unlock()
	s.em.emit(TopicStatus)
}

// heldBack reports whether err is of keyWanted.
func heldBack(err error) bool {
	need, ok := AuthNeeded(err)
	return ok && need.Permission == perm.Keychain
}

// heldOr is err itself when it is of keyWanted, for the user to be asked, and
// else said, which has it in its words.
func heldOr(err, said error) error {
	if heldBack(err) {
		return err
	}
	return said
}

// takenBack reports whether a change that is stored, and for which the reload
// returned err, is to be undone: what the core cannot take for want of the
// keychain (heldBack), or of the TUN of a phone (keptTUN).
func takenBack(err error) bool { return keptTUN(err) || heldBack(err) }

// heldDownLocked reports whether err, of a start, says no more than that the
// core waits for the keychain, and has everything say so then: that is no
// failure. The core is down, and may be waited for (heldLocked). opMu must be
// held.
func (s *Service) heldDownLocked(err error) bool {
	if !heldBack(err) {
		return false
	}
	if s.awaitsHelper() {
		return true
	}
	s.noteHeld()
	s.handleExternalStopLocked(err)
	return true
}

// ---- what runtime.yaml was made of ----

// runtimeInputs is what runtime.yaml was composed of, to tell whether it still
// is what would be composed. No value is in it, only hashes.
type runtimeInputs struct {
	Config string `json:"config"` // configKey of runtime.yaml: of no other file
	// Inputs are the hashes of inputsOf by their path, "" for an empty one.
	Inputs map[string]string `json:"inputs"`
	// Layers are the hashes of layersOf.
	Layers map[string]string `json:"layers"`
	Sealed string            `json:"sealed"` // of the sealed values on the disk
	TUN    bool              `json:"tun"`
	// Node: it has the built-in Tailscale node, with its auth key.
	Node bool `json:"node"`
}

// runtimeInputsFile is beside runtime.yaml.
const runtimeInputsFile = "runtime-inputs.json"

func (s *Service) runtimeInputsPath() string { return filepath.Join(s.workDir, runtimeInputsFile) }

// startSettings are the settings that go into the configuration, but not as
// they are (Input.Managed, Coexist and Tailscale).
type startSettings struct {
	TUN              bool
	ATrustCompat     bool
	ATrust           model.ATrustConfig
	TailscaleCompat  bool
	Tailscale        model.TailscaleConfig
	TailscaleBuiltin model.TailscaleBuiltin
}

// inputsOf hashes what the user and the subscription put into in, made of set,
// by where it is. Not in it are the values that may not be readable, for which
// their ciphertexts stand (sealedDigest), and what depends on the moment: the
// port of the probes, and the VPNs that run beside Lanflow.
func inputsOf(in profile.Input, set model.Settings) map[string]string {
	adv := in.Advanced
	adv.Authentication = nil
	adv.PACMode, adv.PACDirectCN, adv.PACPort = false, false, 0 // not for the core
	adv.KeepLongConnsOnSwitch = false                          // app-only preference (disconnectGroup)
	mg := in.Managed
	mg.TUN, mg.ProbePort = false, 0
	geo := set.Geo              // in has it by way of the download mirror, which nothing reloads for
	geo.UpdatedAt = time.Time{} // of the files beside it
	name := ""                  // what only a script is told
	if slices.ContainsFunc(in.Overrides, func(l profile.Layer) bool { return l.Type == model.OverrideJS && strings.TrimSpace(l.Text) != "" }) {
		name = in.SubName
	}
	out := map[string]string{"Subscription": ""}
	if len(in.Subscription) > 0 {
		out["Subscription"] = contentSHA256(in.Subscription)
	}
	for path, v := range map[string]any{
		"SubName": name, "SubOverride": in.SubOverride, "GlobalOverride": in.GlobalOverride,
		"Overrides": in.Overrides, "CustomRules": in.CustomRules, "ProxyChains": in.ProxyChains,
		"ManualNodes": profile.WithoutSecrets(in.ManualNodes),
		"DNS":         in.DNS, "Sniffer": in.Sniffer, "Geo": geo, "Managed": mg, "Advanced": adv, "Capture": in.Capture,
		"Settings": startSettings{set.TUN, set.ATrustCompat, set.ATrust, set.TailscaleCompat, set.Tailscale, set.TailscaleBuiltin},
	} {
		hashFields(out, path, reflect.ValueOf(v))
	}
	return out
}

// hashFields hashes v at path, a struct by its fields, so that a version of
// Lanflow with a field more finds the others unchanged (sameInputs).
func hashFields(out map[string]string, path string, v reflect.Value) {
	if _, isTime := v.Interface().(time.Time); v.Kind() == reflect.Struct && !isTime {
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				hashFields(out, path+"."+f.Name, v.Field(i))
			}
		}
		return
	}
	out[path] = hashJSON(v.Interface(), false)
}

// hashJSON hashes v, "" for one that says nothing; anyOrder: the order of its
// lists does not count.
func hashJSON(v any, anyOrder bool) string {
	data, _ := json.Marshal(v)
	var plain any
	_ = json.Unmarshal(data, &plain)
	if plain = withoutZeros(plain); plain == nil {
		return ""
	}
	if anyOrder {
		sortLists(plain)
	}
	data, _ = json.Marshal(plain)
	return contentSHA256(data)
}

// sortLists sorts the lists of v, decoded JSON.
func sortLists(v any) {
	switch t := v.(type) {
	case map[string]any:
		for _, e := range t {
			sortLists(e)
		}
	case []any:
		for _, e := range t {
			sortLists(e)
		}
		text := func(e any) string { data, _ := json.Marshal(e); return string(data) }
		slices.SortFunc(t, func(a, b any) int { return strings.Compare(text(a), text(b)) })
	}
}

// The layers of a configuration for what runs beside Lanflow, by their name in
// layersOf, and in startSettings the settings of each.
const (
	layerCoexist   = "Coexist"
	layerTailscale = "Tailscale"
)

// layersOf hashes those layers as they were made: what the detector found, in
// whatever order, with the user's settings.
func layersOf(co profile.Coexist, ts profile.Tailscale) map[string]string {
	if ts.Node != nil {
		n := *ts.Node
		n.AuthKey = "" // SetTailscaleAuthKey sees to it
		ts.Node = &n
	}
	return map[string]string{layerCoexist: hashJSON(co, true), layerTailscale: hashJSON(ts, true)}
}

// layerOfInput is the layer that the input at path is for, "" for none.
func layerOfInput(path string) string {
	switch {
	case strings.HasPrefix(path, "Settings.ATrust"):
		return layerCoexist
	case strings.HasPrefix(path, "Settings.Tailscale"):
		return layerTailscale
	}
	return ""
}

// runLayers are the layers of what the core runs, or did last. only: for want
// of the keychain it runs nothing else, and what is detected or set since
// waits.
type runLayers struct {
	hashes map[string]string
	only   bool
}

// has reports whether the core runs with that layer, whose hash is among now,
// or comes to.
func (l runLayers) has(layer string, now map[string]string) bool {
	return !l.only || l.hashes[layer] == now[layer]
}

// ranLayers is runLayers. Never call with mu held.
func (s *Service) ranLayers() runLayers {
	if s.keyWanted() == nil {
		return runLayers{}
	}
	s.mu.Lock()
	auth, hashes := s.state.settings.Advanced.Authentication, s.state.runtimeLayers
	s.mu.Unlock()
	if !s.lacksSealed(auth) {
		return runLayers{}
	}
	if hashes == nil {
		if kept, _, ok := s.readRuntimeInputs(); ok {
			hashes = kept.Layers
		}
	}
	return runLayers{hashes, true}
}

// withoutZeros returns v, decoded JSON, without the fields that say nothing,
// nil when nothing is left of it.
func withoutZeros(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if e = withoutZeros(e); e == nil {
				delete(t, k)
			} else {
				t[k] = e
			}
		}
		if len(t) == 0 {
			return nil
		}
	case []any:
		for i := range t {
			t[i] = withoutZeros(t[i])
		}
		if len(t) == 0 {
			return nil
		}
	case string:
		if t == "" {
			return nil
		}
	case bool:
		if !t {
			return nil
		}
	case float64:
		if t == 0 {
			return nil
		}
	}
	return v
}

// sameInputs reports whether now is what was kept. A field that is new since
// was at its default then.
func sameInputs(kept, now map[string]string) bool {
	var defaults map[string]string
	for path, h := range now {
		was, known := kept[path]
		if !known && h != "" {
			if defaults == nil {
				set := defaultSettings()
				defaults = inputsOf(settingsInput(set), set)
			}
			was = defaults[path]
		}
		if h != was {
			return false
		}
	}
	return true
}

// sealedDigest hashes the sealed values the configuration takes, as they are
// on the disk.
func (s *Service) sealedDigest() (string, error) {
	auth, err := storedAuth(s.opt.DataDir)
	if err != nil {
		return "", err
	}
	var nodes []string
	if st, ok := s.d.store.(lockedStore); ok {
		if nodes, err = st.StoredSecrets(); err != nil {
			return "", err
		}
	}
	data, err := json.Marshal([]any{auth, nodes})
	return contentSHA256(data), err
}

// readRuntimeInputs returns what is kept of runtime.yaml and that; ok is false
// when it is of another one.
func (s *Service) readRuntimeInputs() (kept runtimeInputs, config []byte, ok bool) {
	data, err := os.ReadFile(s.runtimeInputsPath())
	if err != nil || json.Unmarshal(data, &kept) != nil || kept.Inputs == nil {
		return kept, nil, false
	}
	config, err = os.ReadFile(s.runtime)
	return kept, config, err == nil && configKey(config) == kept.Config
}

func (s *Service) writeRuntimeInputs(kept runtimeInputs) {
	data, err := json.Marshal(kept)
	if err == nil {
		err = fsx.WriteFile(s.runtimeInputsPath(), data, 0o600)
	}
	if err != nil {
		s.alog.Warnf("keep what the core runs: %v", err) // only costs the next start
	}
}

// runtimeFits returns what is kept of runtime.yaml when that is what in, of
// which inputs are, would make, could all of it be read, and the config to run
// then: that file with the hotInputs of now, which in did make. in is made of a,
// which may not be stored. A VPN that came or went beside Lanflow is no change by the
// user: the layer for it waits then (ranLayers). A setting for it is one, unless
// the layer is the same with it.
func (s *Service) runtimeFits(in profile.Input, inputs map[string]string, a composeArgs, now []byte) (kept runtimeInputs, config []byte, ok bool) {
	kept, config, ok = s.readRuntimeInputs()
	if !ok || s.lacksLockedAuth(s.runtime) || kept.TUN != in.Managed.TUN || !s.storedSecrets(a) {
		return kept, nil, false
	}
	is, layers := maps.Clone(inputs), layersOf(in.Coexist, in.Tailscale)
	for path := range is {
		if l := layerOfInput(path); l != "" && kept.Layers[l] == layers[l] {
			is[path] = kept.Inputs[path]
		}
	}
	if !sameInputs(kept.Inputs, is) {
		return kept, nil, false
	}
	if sealed, err := s.sealedDigest(); err != nil || sealed != kept.Sealed {
		return kept, nil, false
	}
	config, err := withHot(config, now)
	if err != nil {
		s.alog.Warnf("what the core ran does not run again: %v", err)
	}
	return kept, config, err == nil
}

// storedSecrets reports whether the credentials in a are those that are stored,
// which sealedDigest is of.
func (s *Service) storedSecrets(a composeArgs) bool {
	if a.useManualNodes && !profile.SameSecrets(a.manualNodes, s.d.store.ManualNodes()) {
		return false
	}
	return a.settings == nil || slices.Equal(a.settings.Advanced.Authentication, s.Settings().Advanced.Authentication)
}

// hotInput is an input that the running core is told without a config
// (settingsPatch).
type hotInput struct {
	path  string // in inputsOf
	field string // the one that says it, of a top-level key with more in it
}

// hotInputs are those, by the top-level key of the config that says each.
var hotInputs = map[string]hotInput{
	"mode": {path: "Managed.Mode"}, "mixed-port": {path: "Managed.MixedPort"},
	"allow-lan": {path: "Managed.AllowLAN"}, "log-level": {path: "Managed.LogLevel"},
	"port": {path: "Advanced.HTTPPort"}, "socks-port": {path: "Advanced.SocksPort"},
	"tcp-concurrent": {path: "Advanced.TCPConcurrent"}, "interface-name": {path: "Advanced.InterfaceName"},
	"sniffer": {path: "Sniffer.Enable", field: "enable"},
}

// withHot is the config last with what now, composed of the settings there are,
// says of hotInputs: the running core learned that without a config. An error
// means that last cannot say it, and is not to run.
func withHot(last, now []byte) ([]byte, error) {
	return profile.WithKeys(last, now, hotFields())
}

// hotFields are hotInputs for profile.WithKeys.
func hotFields() map[string]string {
	fields := make(map[string]string, len(hotInputs))
	for key, h := range hotInputs {
		fields[key] = h.field
	}
	return fields
}

// optionalHot are the hotInputs that the settings may leave to the subscription
// and the overrides.
var optionalHot = []string{"port", "socks-port", "tcp-concurrent", "interface-name"}

// withHotSet is withHot for a now composed of the settings alone: what they
// leave open stays as last has it.
func withHotSet(last, now []byte) ([]byte, error) {
	var says map[string]any
	if err := yaml.Unmarshal(now, &says); err != nil {
		return nil, err
	}
	fields := hotFields()
	for _, key := range optionalHot {
		if _, set := says[key]; !set {
			delete(fields, key)
		}
	}
	return profile.WithKeys(last, now, fields)
}

// ranLocked keeps what p, which the core has just taken, was made of. opMu
// must be held, and p made of what is stored.
func (s *Service) ranLocked(p prepared) {
	kept := runtimeInputs{Config: configKey(p.out.YAML), Inputs: p.inputs, Layers: p.layers, TUN: p.tun, Node: p.node}
	var err error
	if kept.Sealed, err = s.sealedDigest(); err != nil || p.inputs == nil {
		_ = os.Remove(s.runtimeInputsPath()) // it is of another config anyway
		return
	}
	s.writeRuntimeInputs(kept)
}

// toldLocked keeps what the running core has been told without a config, as
// set says it (hotInputs), and the settings that made no difference to the
// layers it has. opMu must be held.
func (s *Service) toldLocked(set model.Settings) {
	s.mu.Lock()
	s.state.runtimeLines = nil // of before
	s.mu.Unlock()
	kept, _, ok := s.readRuntimeInputs()
	if !ok {
		return
	}
	now := inputsOf(settingsInput(set), set)
	for _, h := range hotInputs {
		kept.Inputs[h.path] = now[h.path]
	}
	s.mu.Lock()
	info, tsInfo, sysDNS := s.state.coexist, s.state.tailscale, s.state.net.DNS
	s.mu.Unlock()
	layers := layersOf(coexistInput(info, set, sysDNS), tailscaleInput(tsInfo, set, sysDNS))
	for path, h := range now {
		if l := layerOfInput(path); l != "" && kept.Layers[l] == layers[l] {
			kept.Inputs[path] = h
		}
	}
	s.writeRuntimeInputs(kept)
}

// forgetAuthKeyLocked is called when the auth key of the built-in Tailscale
// node is another one: a runtime.yaml with the one before does not run again.
// opMu must be held.
func (s *Service) forgetAuthKeyLocked() {
	if kept, _, ok := s.readRuntimeInputs(); ok && !kept.Node {
		return
	}
	if err := os.Remove(s.runtimeInputsPath()); err != nil && !os.IsNotExist(err) {
		s.alog.Warnf("forget what the core ran: %v", err)
	}
}

// settingsInput is the part of an Input that is set alone.
func settingsInput(set model.Settings) profile.Input {
	return profile.Input{
		DNS: set.DNS, Sniffer: set.Sniffer, Geo: set.Geo, Advanced: set.Advanced,
		Managed: profile.Managed{MixedPort: set.MixedPort, AllowLAN: set.AllowLAN, Mode: set.Mode, LogLevel: set.LogLevel,
			TUNStack: composeTUNStack(set.TUNStack, set.CoreVersion), IPv6: set.Advanced.IPv6},
	}
}
