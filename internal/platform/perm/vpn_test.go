package perm

import (
	"context"
	"errors"
	"slices"
	"testing"

	"lanflow/internal/platform/tunnel"
)

// phoneVPN is a tunnel whose permission the test plays the system of.
type phoneVPN struct {
	tunnel.Tunnel
	state tunnel.VPNState
	err   error
	yes   bool
	calls []string
}

func (p *phoneVPN) VPNState(context.Context) (tunnel.VPNState, error) {
	p.calls = append(p.calls, "state")
	return p.state, p.err
}

func (p *phoneVPN) AskVPN(context.Context) (bool, error) {
	p.calls = append(p.calls, "ask")
	if p.err == nil && p.yes {
		p.state = tunnel.VPNReady
	}
	return p.yes, p.err
}

func (p *phoneVPN) EnableVPN(context.Context) error {
	p.calls = append(p.calls, "enable")
	return p.err
}

func (p *phoneVPN) OpenVPNSettings(context.Context) error {
	p.calls = append(p.calls, "settings")
	return p.err
}

func TestVPNState(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		state tunnel.VPNState
		err   error
		want  State
	}{
		{tunnel.VPNMissing, nil, NotAsked},
		{tunnel.VPNReady, nil, Allowed},
		{tunnel.VPNOff, nil, Allowed}, // another VPN has its place: there is nothing to allow
		{tunnel.VPNForbidden, nil, Restricted},
		{tunnel.VPNMissing, errors.New("no answer"), Unknown},
	} {
		p := &phoneVPN{state: c.state, err: c.err}
		if got := (&vpn{t: p}).Query(ctx); got != c.want {
			t.Errorf("state %d, %v: %s, want %s", c.state, c.err, got, c.want)
		}
		if !slices.Equal(p.calls, []string{"state"}) {
			t.Errorf("a query did %v", p.calls)
		}
	}
}

// Neither iOS nor Android tells a no from never having asked: it is remembered
// until the VPN is allowed, and then forgotten, for the user may remove it.
func TestVPNRefused(t *testing.T) {
	ctx := context.Background()
	p := &phoneVPN{}
	v := &vpn{t: p}
	if st, err := v.Request(ctx); st != Denied || err != nil {
		t.Fatalf("Request = %s, %v", st, err)
	}
	if st := v.Query(ctx); st != Denied || !st.CanAsk() {
		t.Fatalf("after a no: %s", st)
	}
	p.yes = true
	if st, err := v.Request(ctx); st != Allowed || err != nil {
		t.Fatalf("Request = %s, %v", st, err)
	}
	p.state = tunnel.VPNMissing // removed in the system settings
	if st := v.Query(ctx); st != NotAsked {
		t.Fatalf("after its removal: %s", st)
	}
	p.err = errors.New("no window")
	if st, err := v.Request(ctx); err == nil || st == Denied {
		t.Fatalf("Request = %s, %v: a failure is no refusal", st, err)
	}
}

func TestVPNOnPhonesAlone(t *testing.T) {
	if tunnel.Current() != nil {
		t.Fatal("this build has a tunnel")
	}
	if _, ok := System()[VPN]; ok {
		t.Fatal("a computer has a VPN to allow")
	}
	tunnel.Register(&phoneVPN{})
	t.Cleanup(func() { tunnel.Register(nil) })
	if _, ok := System()[VPN]; !ok {
		t.Fatal("a phone has none")
	}
}
