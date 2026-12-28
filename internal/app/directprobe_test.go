package app

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/tunnel"
)

type runningRunner struct{ noTunnelRunner }

func (runningRunner) Running() bool { return true }

// statusTunnel is a tunnel that can ask the system for the VPN's state.
type statusTunnel struct {
	fakeTunnel
	up func(context.Context) (bool, error)
}

func (t *statusTunnel) Up(ctx context.Context) (bool, error) { return t.up(ctx) }

// On iOS the tunnel takes the app's own requests, so unless the system says
// the VPN is down there is no client for the direct exit, whatever this run
// of the app started or stopped itself; Android leaves the app out of its
// VPN.
func TestPhoneDirectProbe(t *testing.T) {
	saved := onAndroid
	t.Cleanup(func() { onAndroid = saved })
	system := func(r core.Runner, up bool, err error) tunnel.Tunnel {
		return &statusTunnel{fakeTunnel{r: r}, func(context.Context) (bool, error) { return up, err }}
	}
	for _, c := range []struct {
		name    string
		android bool
		tun     tunnel.Tunnel
		refused bool
	}{
		{"iOS, started here", false, system(runningRunner{}, true, nil), true},
		{"iOS, starting, the system not there yet", false, system(runningRunner{}, false, nil), true},
		{"iOS, turned on in the system's settings", false, system(noTunnelRunner{}, true, nil), true},
		{"iOS, the query fails", false, system(noTunnelRunner{}, false, errors.New("no answer")), true},
		{"iOS, nothing to ask", false, &fakeTunnel{r: noTunnelRunner{}}, true},
		{"iOS, down", false, system(noTunnelRunner{}, false, nil), false},
		{"iOS, no tunnel in the build", false, nil, false},
		{"Android, VPN up", true, &fakeTunnel{r: runningRunner{}}, false},
		{"Android, VPN down", true, &fakeTunnel{r: noTunnelRunner{}}, false},
	} {
		onAndroid = func() bool { return c.android }
		client, err := phoneDeps(deps{}, c.tun).directProbe(context.Background(), time.Second)
		if c.refused {
			if !errors.Is(err, errTunnelDirect) || client != nil {
				t.Errorf("%s: %v, %v; want errTunnelDirect and no client", c.name, client, err)
			}
		} else if err != nil || client == nil || client.Timeout != time.Second {
			t.Errorf("%s: %v, %v", c.name, client, err)
		}
	}
}

// Another app's VPN takes the app's requests on iOS as Lanflow's own does,
// while the system says that Lanflow's is down.
func TestPhoneDirectProbeOtherVPN(t *testing.T) {
	saved := onAndroid
	t.Cleanup(func() { onAndroid = saved })
	down := &statusTunnel{fakeTunnel{r: noTunnelRunner{}}, func(context.Context) (bool, error) { return false, nil }}
	wifi, vpn := netinfo.Route{Interface: "en0"}, netinfo.Route{Interface: "utun4", TUN: true}
	for _, c := range []struct {
		name    string
		android bool
		tun     tunnel.Tunnel
		routes  []netinfo.Route // to each of routeSamples
		err     error
		refused bool
	}{
		{"iOS, another VPN", false, down, []netinfo.Route{vpn, vpn}, nil, true},
		{"iOS, another VPN for a part", false, down, []netinfo.Route{wifi, vpn}, nil, true},
		{"iOS, another VPN, no tunnel in the build", false, nil, []netinfo.Route{vpn, vpn}, nil, true},
		{"iOS, Wi-Fi", false, down, []netinfo.Route{wifi, wifi}, nil, false},
		{"iOS, not known", false, down, []netinfo.Route{{}, {}}, errors.New("no such interface"), false},
		{"Android", true, down, []netinfo.Route{vpn, vpn}, nil, false},
	} {
		onAndroid = func() bool { return c.android }
		d := phoneDeps(deps{routeTo: func(_ context.Context, a netip.Addr) (netinfo.Route, error) {
			return c.routes[slices.Index(routeSamples, a)], c.err
		}}, c.tun)
		client, err := d.directProbe(context.Background(), time.Second)
		if refused := errors.Is(err, errTunnelDirect); refused != c.refused || refused != (client == nil) {
			t.Errorf("%s: %v, %v; want refused = %v", c.name, client, err, c.refused)
		}
	}
}

// A system that does not answer is not waited for without end.
func TestPhoneDirectProbeStatusHangs(t *testing.T) {
	saved := onAndroid
	t.Cleanup(func() { onAndroid = saved })
	onAndroid = func() bool { return false }
	synctest.Test(t, func(t *testing.T) {
		tun := &statusTunnel{fakeTunnel{r: noTunnelRunner{}}, func(ctx context.Context) (bool, error) {
			<-ctx.Done()
			return false, ctx.Err()
		}}
		start := time.Now()
		client, err := phoneDeps(deps{}, tun).directProbe(context.Background(), time.Second)
		if !errors.Is(err, errTunnelDirect) || client != nil {
			t.Errorf("%v, %v; want errTunnelDirect and no client", client, err)
		}
		if d := time.Since(start); d != tunnelStatusTimeout {
			t.Errorf("waited %s, want %s", d, tunnelStatusTimeout)
		}
	})
}

// The 网络 page's address of a phone is measured past the VPN too, or not.
func TestPhoneMeasuresOwnAddress(t *testing.T) {
	saved := onAndroid
	t.Cleanup(func() { onAndroid = saved })
	onAndroid = func() bool { return false }
	tun := &statusTunnel{fakeTunnel{r: noTunnelRunner{}}, func(context.Context) (bool, error) { return true, nil }}
	d := phoneDeps(deps{loc: locate.New("", "", "")}, tun)
	if ep, err := d.loc.Direct(context.Background()); !errors.Is(err, errTunnelDirect) || ep.IP != "" {
		t.Errorf("Direct under the VPN = %+v, %v", ep, err)
	}
}

// Under a phone's VPN the address is not known, which is no failure, and it is
// looked up as soon as that stops or the user comes back, long before a retry.
func TestYouWithoutVPN(t *testing.T) {
	savedPhone, savedWait := onPhone, youBackoff
	t.Cleanup(func() { onPhone, youBackoff = savedPhone, savedWait })
	onPhone = func() bool { return true }
	youBackoff = []time.Duration{time.Hour}
	for name, after := range map[string]func(*harness) error{
		"stopped":   func(h *harness) error { return h.s.StopCore() },
		"came back": func(h *harness) error { h.s.SetBackground(true); h.s.SetBackground(false); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			var up atomic.Bool
			up.Store(true)
			h := newHarness(t, func(h *harness) {
				h.loc.directErr = func() error {
					if up.Load() {
						return errTunnelDirect
					}
					return nil
				}
			})
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			if !waitFor(func() bool { return h.s.NetInfo().PublicIPStatus == model.PublicIPUnderVPN }) {
				t.Fatalf("under the VPN: %+v", h.s.NetInfo())
			}
			if n := h.s.NetInfo(); n.PublicIPError != "" || h.s.You() != nil {
				t.Errorf("under the VPN: %+v, %+v", n, h.s.You())
			}
			up.Store(false)
			if err := after(h); err != nil {
				t.Fatal(err)
			}
			if !waitFor(func() bool { return h.s.You() != nil && h.s.NetInfo().PublicIPStatus == "ok" }) {
				t.Errorf("without it: %+v", h.s.NetInfo())
			}
		})
	}
}

// A lookup that gave up in Android's background goes on as the user is back,
// also with no VPN on.
func TestYouAfterAndroidBackground(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })
	onPhone, onAndroid = func() bool { return true }, func() bool { return true }
	var offline atomic.Bool
	offline.Store(true)
	h := newHarness(t, func(h *harness) {
		h.loc.directErr = func() error {
			if offline.Load() {
				return errors.New("offline")
			}
			return nil
		}
	})
	h.s.SetBackground(true)
	h.s.refreshYou()
	if !waitFor(func() bool { return h.s.NetInfo().PublicIPStatus == "failed" }) {
		t.Fatalf("offline: %+v", h.s.NetInfo())
	}
	offline.Store(false)
	h.s.SetBackground(false)
	h.s.AndroidResumed()
	if !waitFor(func() bool { return h.s.You() != nil }) {
		t.Errorf("back: %+v", h.s.NetInfo())
	}
}

// On a desktop the client is the bound one, or there is none: never the
// plain direct client. No request is made.
func TestPhysicalProbeNoFallback(t *testing.T) {
	client, err := physicalProbe(context.Background(), time.Second)
	if err != nil {
		if client != nil {
			t.Fatalf("client %v next to the error %v", client, err)
		}
		return // this machine has no physical interface
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == netx.Direct(time.Second).Transport || !tr.DisableKeepAlives {
		t.Fatalf("transport = %+v, want the bound client's", client.Transport)
	}
}
