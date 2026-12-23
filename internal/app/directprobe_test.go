package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/netx"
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
