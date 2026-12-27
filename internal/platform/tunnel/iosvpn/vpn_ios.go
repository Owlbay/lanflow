//go:build ios

package iosvpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/unix"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/plugin"
)

// pluginID is the plugin of the VPN (ios/mygo-plugin.json).
const pluginID = "lanflowtunnel"

// stopTimeout bounds how long Stop waits for the system to report the VPN
// down.
const stopTimeout = 5 * time.Second

// The states of the configuration (VPN.State).
const (
	StateNone = "none"
	StateOff  = "off" // another VPN has its place
	StateOn   = "on"
)

// VPN is the packet tunnel as a core.Runner: Start hands the config over
// and starts the VPN, whose extension runs the core. It is also a
// core.ConfigStager (the extension stages every reload: the TUN's
// descriptor is only known there) and a core.Adopter (the VPN outlives the
// app, which may find it running when it starts again).
type VPN struct {
	wireOnce sync.Once
	mu       sync.Mutex
	status   string        // the last status the system reported
	changed  chan struct{} // closed and replaced on every status
	active   bool          // started or adopted, and not stopped since
	stopping bool          // Stop was called: the VPN going down is expected
	exited   chan error    // replaced on every Start
}

// New returns the VPN.
func New() *VPN {
	return &VPN{
		changed: make(chan struct{}),
		exited:  make(chan error, 1),
	}
}

var (
	_ core.Runner       = (*VPN)(nil)
	_ core.ConfigStager = (*VPN)(nil)
	_ core.Adopter      = (*VPN)(nil)
	_ core.ConfigKeeper = (*VPN)(nil)
	_ core.TUNKeeper    = (*VPN)(nil)
)

// Paths returns the core's paths in the App Group container.
func (v *VPN) Paths() (Paths, error) {
	g, err := groupContainer()
	if err != nil {
		return Paths{}, err
	}
	return PathsIn(g), nil
}

// ControllerAddress is the controller's socket in the container, or ""
// when the container is unavailable (the start then fails saying why).
func (v *VPN) ControllerAddress() string {
	p, err := v.Paths()
	if err != nil {
		return ""
	}
	return p.Controller
}

func (v *VPN) wire() {
	v.wireOnce.Do(func() {
		plugin.On(pluginID, "status", v.onStatus)
		// The extension only speaks while the app is not in front: it has the
		// language that was chosen last by then.
		mygo.Power.OnSuspend(func() {
			if p, err := v.Paths(); err == nil {
				_ = handNotices(p)
			}
		})
	})
}

// SetEndNotices has the extension notify the user of how the VPN ends, or not,
// at once: one that is up reads it only as it ends.
func (v *VPN) SetEndNotices(on bool) {
	if endNoticesOff.Swap(!on) == !on {
		return // handed over with the config, and as the app is suspended
	}
	if p, err := v.Paths(); err == nil {
		_ = handNotices(p)
	}
}

type statusEvent struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

func down(status string) bool { return status == "disconnected" || status == "invalid" || status == "" }

func (v *VPN) onStatus(data []byte) {
	var ev statusEvent
	if json.Unmarshal(data, &ev) != nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.status = ev.Status
	close(v.changed)
	v.changed = make(chan struct{})
	if !down(ev.Status) || !v.active || v.stopping {
		return
	}
	v.active = false
	select {
	case v.exited <- v.exitError(ev.Error):
	default:
	}
}

// exitError explains a VPN that went down by itself, of which iOS says said.
func (v *VPN) exitError(said string) error {
	p, err := v.Paths()
	if err != nil {
		return wentDown(said, "")
	}
	e, ok := takeEnd(p)
	return exitOf(e, ok, said, lastLog(p))
}

// lastLog is what the end of the core's log says of an exit.
func lastLog(p Paths) string { return tail(filepath.Join(p.Home, logName), 20) }

// LastEnd is how the VPN ended that this run of the app finds down, as
// tunnel.LastEnd has it.
func (v *VPN) LastEnd() error {
	p, err := v.Paths()
	if err != nil {
		return nil
	}
	var boot time.Time
	if tv, err := unix.SysctlTimeval("kern.boottime"); err == nil {
		boot = time.Unix(tv.Unix())
	}
	return lastEnd(p, boot, func() string { return lastLog(p) })
}

// askStatus asks the system for the VPN's status.
func (v *VPN) askStatus(ctx context.Context) (string, error) {
	var r struct {
		Status string `json:"status"`
	}
	err := plugin.Call(ctx, pluginID, "status", nil, &r)
	return r.Status, err
}

// queryStatus asks the system for the VPN's status and keeps it.
func (v *VPN) queryStatus(ctx context.Context) (string, error) {
	st, err := v.askStatus(ctx)
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	v.status = st
	v.mu.Unlock()
	return st, nil
}

// Up asks the system whether the VPN is up, whoever started it; only a VPN
// that is certainly down is not. It leaves the kept status alone: a late
// answer must not hide a newer event from waitDown.
func (v *VPN) Up(ctx context.Context) (bool, error) {
	st, err := v.askStatus(ctx)
	if err != nil {
		return false, err
	}
	return !confirmedDown(st), nil
}

// waitDown waits until the system reports the VPN down.
func (v *VPN) waitDown(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	for {
		v.mu.Lock()
		st, ch := v.status, v.changed
		v.mu.Unlock()
		if down(st) {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return fmt.Errorf(i18n.T("系统 VPN 未能停止：%w"), ctx.Err())
		}
	}
}

// codeNoVPN is the plugin's error for a start with no configuration of ours
// in the system, or with one that is not enabled.
const codeNoVPN = "NoVPN"

// State says how the configuration of the VPN stands in the system: StateNone,
// StateOff or StateOn. It makes and changes none.
func (v *VPN) State(ctx context.Context) (string, error) {
	var r struct {
		State string `json:"state"`
	}
	err := plugin.Call(ctx, pluginID, "state", nil, &r)
	return r.State, err
}

// Ask makes the configuration where there is none, for which iOS asks the
// user, and reports whether it is there now. iOS does not take the prompt
// back: Ask waits for the answer whatever becomes of ctx.
func (v *VPN) Ask(ctx context.Context) (bool, error) {
	var r struct {
		Allowed bool `json:"allowed"`
	}
	err := plugin.Call(context.WithoutCancel(ctx), pluginID, "allow", nil, &r)
	return r.Allowed, err
}

// Enable enables the configuration where another VPN has its place.
func (v *VPN) Enable(ctx context.Context) error {
	return plugin.Call(ctx, pluginID, "enable", nil, nil)
}

// OpenSettings opens Lanflow's page in the system settings: iOS has no way to
// the one of the VPNs.
func (v *VPN) OpenSettings(ctx context.Context) error {
	return plugin.Call(ctx, pluginID, "settings", nil, nil)
}

// Start hands the config over and starts the VPN. A VPN still up from an
// earlier run of the app is stopped first, so the core runs this config.
func (v *VPN) Start(ctx context.Context, spec core.Spec) error {
	v.wire()
	p, err := v.Paths()
	if err != nil {
		return err
	}
	if err := checkSocket(p.Controller); err != nil {
		return err
	}
	if err := handOver(p, spec.WorkDir, spec.Config); err != nil {
		return fmt.Errorf(i18n.T("无法把配置交给系统 VPN：%w"), err)
	}
	if st, err := v.queryStatus(ctx); err == nil && !down(st) {
		if err := v.Stop(ctx); err != nil {
			return err
		}
	}
	takeEnd(p) // of a run before: this one may fail before it has one
	v.mu.Lock()
	v.active, v.stopping = true, false
	v.exited = make(chan error, 1)
	v.mu.Unlock()
	if err := plugin.Call(ctx, pluginID, "start", nil, nil); err != nil {
		v.mu.Lock()
		v.active = false
		v.mu.Unlock()
		if ne := (*mygo.NativeError)(nil); errors.As(err, &ne) && ne.Code == codeNoVPN {
			return core.ErrVPNMissing
		}
		return fmt.Errorf(i18n.T("无法启动系统 VPN：%w"), err)
	}
	return nil
}

// Stop takes the VPN down, which ends the core.
func (v *VPN) Stop(ctx context.Context) error {
	v.wire()
	v.mu.Lock()
	v.stopping = true
	v.mu.Unlock()
	defer func() {
		v.mu.Lock()
		v.active = false
		v.mu.Unlock()
	}()
	if err := plugin.Call(ctx, pluginID, "stop", nil, nil); err != nil {
		return fmt.Errorf(i18n.T("无法停止系统 VPN：%w"), err)
	}
	if _, err := v.queryStatus(ctx); err != nil {
		return nil // the system knows no VPN of ours: nothing runs
	}
	if err := v.waitDown(ctx); err != nil {
		return err
	}
	if p, err := v.Paths(); err == nil {
		takeEnd(p) // however it went: nothing to tell when the app opens again
	}
	return nil
}

func (v *VPN) Running() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.active
}

func (v *VPN) Exited() <-chan error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.exited
}

// StageConfig hands the config over again and has the extension stage it
// with its TUN descriptor; the path it answers is the one to reload.
func (v *VPN) StageConfig(ctx context.Context, spec core.Spec) (string, error) {
	p, err := v.Paths()
	if err != nil {
		return "", err
	}
	if err := handOver(p, spec.WorkDir, spec.Config); err != nil {
		return "", fmt.Errorf(i18n.T("无法把配置交给系统 VPN：%w"), err)
	}
	// Before a start the tunnel is not up to stage it: the handed-over
	// copy is the config, and the extension stages it as it starts (Start
	// hands that same file over again, unchanged).
	if st, err := v.queryStatus(ctx); err != nil || (st != "connected" && st != "reasserting") {
		return filepath.Join(p.Home, sourceName), nil
	}
	var reply struct {
		Data string `json:"data"`
	}
	if err := plugin.Call(ctx, pluginID, "message", map[string]string{"data": `{"op":"stage"}`}, &reply); err != nil {
		return "", fmt.Errorf(i18n.T("系统 VPN 未能接收配置：%w"), err)
	}
	var r struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(reply.Data), &r); err != nil {
		return "", fmt.Errorf(i18n.T("系统 VPN 的回复无法解析：%w"), err)
	}
	if r.Error != "" {
		return "", errors.New(r.Error)
	}
	return r.Path, nil
}

// Adopt takes over a VPN that is up (the app was ended and opened again
// while it ran); the manager then checks its controller answers.
func (v *VPN) Adopt(ctx context.Context, _ core.Spec) error {
	v.wire()
	st, err := v.queryStatus(ctx)
	if err != nil {
		return err
	}
	if st != "connected" && st != "reasserting" {
		return core.ErrNothingToAdopt
	}
	v.mu.Lock()
	v.active, v.stopping = true, false
	v.exited = make(chan error, 1)
	v.mu.Unlock()
	return nil
}

// KeptConfig returns the config that the extension runs.
func (v *VPN) KeptConfig(spec core.Spec) ([]byte, error) {
	p, err := v.Paths()
	if err != nil {
		return nil, err
	}
	return kept(p, spec.WorkDir)
}

// KeepsTUN implements core.TUNKeeper.
func (v *VPN) KeepsTUN(runs, next []byte) bool { return KeepsTUN(runs, next) }

// Release forgets the VPN without stopping it.
func (v *VPN) Release() {
	v.mu.Lock()
	v.active = false
	v.mu.Unlock()
}
