package perm

import (
	"context"
	"sync/atomic"

	"lanflow/internal/platform/tunnel"
)

// addVPN: a phone's system lets an app have a VPN once the user has allowed
// it (package tunnel). A computer has no such thing.
func addVPN(m Items) {
	if t, ok := tunnel.Current().(tunnel.Permission); ok {
		m[VPN] = &vpn{t: t}
	}
}

type vpn struct {
	t tunnel.Permission
	// refused is that the user's last answer was no, for this run: neither
	// system tells it from never having been asked.
	refused atomic.Bool
}

func (v *vpn) Query(ctx context.Context) State {
	st, err := v.t.VPNState(ctx)
	switch {
	case err != nil:
		return Unknown
	case st == tunnel.VPNReady, st == tunnel.VPNOff:
		v.refused.Store(false)
		return Allowed
	case st == tunnel.VPNForbidden:
		return Restricted
	case v.refused.Load():
		return Denied
	}
	return NotAsked
}

// Request asks also again after a no: iOS and Android both do. The prompt
// stays until it is answered, whatever becomes of ctx.
func (v *vpn) Request(ctx context.Context) (State, error) {
	ok, err := v.t.AskVPN(ctx)
	switch {
	case err != nil:
		return Unknown, err
	case !ok:
		v.refused.Store(true)
		return Denied, nil
	}
	v.refused.Store(false)
	return Allowed, nil
}

func (v *vpn) OpenSettings(ctx context.Context) error { return v.t.OpenVPNSettings(ctx) }
