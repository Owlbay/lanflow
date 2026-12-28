package app

import (
	"context"
	"net/http"
	"net/netip"
	"runtime"
	"slices"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/locate"
	"lanflow/internal/netx"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/platform/tunnel"
)

// onPhone reports whether this build runs on a phone (iOS or Android),
// where the system VPN (package tunnel) replaces the system proxy and the
// TUN helper. A variable so that tests on a desktop can play a phone.
var onPhone = func() bool { return runtime.GOOS == "ios" || runtime.GOOS == "android" }

// onAndroid reports whether this build runs on Android, which has per-app
// routing and battery strategies. A variable, as onPhone.
var onAndroid = func() bool { return runtime.GOOS == "android" }

// phoneDeps adapts the desktop dependencies to a phone: the core runs in
// the system VPN t (nil when this build registered none: every start then
// fails with tunnel.ErrNoTunnel), there is no system proxy, no system DNS
// to set, no helper to install, no stray core of another run to find, no
// other VPN client to detect and no process icons.
//
// The VPN plays the part of the helper: TUN is always available, and the
// exec and helper runners are one and the same, the VPN's.
func phoneDeps(d deps, t tunnel.Tunnel) deps {
	d.directProbe = phoneProbe(t, d.routeTo) // the leak check goes without routeTo, below
	d.core = phoneCore{t}
	d.sys = phoneSysProxy{}
	d.dns = nil
	d.helper = phoneHelper{}
	d.stray = nil
	d.otherTUN = nil
	d.portOwner = nil
	d.v6Route = nil
	d.routeTo = nil     // the VPN is the way, see leakPath
	d.physicalDNS = nil // no socket gets past the VPN
	d.vpnDetect = nil
	d.tsDetect = nil
	d.fileIcon = nil
	d.directNet = nil // the gateway is not known
	if l, ok := d.loc.(*locate.Locator); ok && l != nil {
		l.MeasurePastVPN(d.directProbe)
	}
	if ah, ok := t.(tunnel.AndroidHost); ok {
		d.android = ah
	}
	if vpn, ok := t.(tunnel.Permission); ok {
		d.vpn = vpn
	}
	if sys, ok := t.(tunnel.SystemStatus); ok {
		d.vpnUp = sys.Up
	}
	if e, ok := t.(tunnel.LastEnd); ok {
		d.vpnEnd = e.LastEnd
	}
	if n, ok := t.(tunnel.EndNotices); ok {
		d.vpnNotices = n.SetEndNotices
	}
	return d
}

// tunnelStatusTimeout bounds the question to the system whether the VPN is
// up.
const tunnelStatusTimeout = 3 * time.Second

var errTunnelDirect = i18n.Error("隧道运行时无法检测直连出口")

// phoneProbe is deps.directProbe on a phone. Android leaves the app out of
// its own VPN, so a plain direct client is the direct exit. On iOS the
// tunnel takes the app's connections too, and sockets cannot be bound past
// it: only while it is down is there a direct exit to measure. The user can
// turn the VPN on in the system's settings, which this run of the app does
// not count as running, so the system is asked, and no answer counts as up.
// It tells of Lanflow's own VPN only; another app's takes the connections as
// well, and shows in where the routes lead (routeTo, nil = unknown).
//
// The answer holds for the moment of the call: the tunnel can come up while
// the client is in use. Call it again after the last request, and drop the
// results when it fails.
func phoneProbe(t tunnel.Tunnel, routeTo func(context.Context, netip.Addr) (netinfo.Route, error)) func(context.Context, time.Duration) (*http.Client, error) {
	return func(ctx context.Context, timeout time.Duration) (*http.Client, error) {
		if !onAndroid() && (t != nil && !tunnelDown(ctx, t) || leadsIntoTUN(ctx, routeTo)) {
			return nil, errTunnelDirect
		}
		return netx.DirectFresh(timeout), nil
	}
}

// tunnelDown reports whether the system confirms that t is down.
func tunnelDown(ctx context.Context, t tunnel.Tunnel) bool {
	if t.Runner().Running() { // also while it starts, before the system says so
		return false
	}
	sys, ok := t.(tunnel.SystemStatus)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, tunnelStatusTimeout)
	defer cancel()
	up, err := sys.Up(ctx)
	return err == nil && !up
}

// leadsIntoTUN reports whether a VPN takes the way out to any of
// routeSamples. A route that cannot be looked up does not count: the VPN that
// is known of, Lanflow's, is asked about by itself.
func leadsIntoTUN(ctx context.Context, routeTo func(context.Context, netip.Addr) (netinfo.Route, error)) bool {
	return routeTo != nil && slices.ContainsFunc(routeSamples, func(a netip.Addr) bool {
		r, err := routeTo(ctx, a)
		return err == nil && r.TUN
	})
}

// phoneControllerAddress is the controller endpoint on a phone: the
// tunnel's when it names one, else core's default.
func phoneControllerAddress(t tunnel.Tunnel) string {
	if t != nil {
		if a := t.ControllerAddress(); a != "" {
			return a
		}
	}
	return core.ControllerAddress()
}

// phoneCore is coreTools over a tunnel.
type phoneCore struct{ t tunnel.Tunnel }

func (c phoneCore) FindBinary(string) (string, error) {
	if c.t == nil {
		return "", tunnel.ErrNoTunnel
	}
	return c.t.Binary()
}

func (c phoneCore) Version(ctx context.Context, _ string) (string, error) {
	if c.t == nil {
		return "", tunnel.ErrNoTunnel
	}
	return c.t.Version(ctx)
}

func (c phoneCore) Validate(ctx context.Context, _, workDir, config string) error {
	if c.t == nil {
		return tunnel.ErrNoTunnel
	}
	return c.t.Validate(ctx, workDir, config)
}

func (c phoneCore) ExecRunner() core.Runner   { return c.runner() }
func (c phoneCore) HelperRunner() core.Runner { return c.runner() }

func (c phoneCore) runner() core.Runner {
	if c.t == nil {
		return noTunnelRunner{}
	}
	return c.t.Runner()
}

// noTunnelRunner refuses to start: a phone build without a tunnel.
type noTunnelRunner struct{}

func (noTunnelRunner) Start(context.Context, core.Spec) error { return tunnel.ErrNoTunnel }
func (noTunnelRunner) Stop(context.Context) error             { return nil }
func (noTunnelRunner) Running() bool                          { return false }
func (noTunnelRunner) Exited() <-chan error                   { return nil }

// phoneSysProxy: phones have no system proxy an app may set.
type phoneSysProxy struct{}

var errPhoneSysProxy = i18n.Error("手机上没有系统代理，请使用 VPN 模式")

func (phoneSysProxy) Set(string, int, []string) error   { return errPhoneSysProxy }
func (phoneSysProxy) Clear() error                      { return nil }
func (phoneSysProxy) SetPAC(string) error               { return errPhoneSysProxy }
func (phoneSysProxy) Get() (sysproxy.State, error)      { return sysproxy.State{}, nil }
func (phoneSysProxy) Snapshot() (sysproxy.Saved, error) { return nil, nil }
func (phoneSysProxy) Restore(sysproxy.Saved) error      { return nil }

// phoneHelper: the system VPN needs no helper; it is always "installed".
type phoneHelper struct{}

func (phoneHelper) Check(context.Context) error                           { return nil }
func (phoneHelper) CheckCore(context.Context, string) error               { return nil }
func (phoneHelper) SetBundled(context.Context, string) error              { return nil }
func (phoneHelper) Install(context.Context, helper.InstallOptions) error  { return nil }
func (phoneHelper) Register(context.Context, helper.InstallOptions) error { return nil }
func (phoneHelper) Uninstall(context.Context) error                       { return nil }
