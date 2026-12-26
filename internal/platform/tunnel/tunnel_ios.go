//go:build ios

package tunnel

import (
	"context"

	"lanflow/internal/core"
	"lanflow/internal/platform/tunnel/iosvpn"
)

// On iOS the core is Mihomo built into the packet tunnel extension
// (package iosvpn).
func init() { Register(iosTunnel{iosvpn.New()}) }

type iosTunnel struct{ vpn *iosvpn.VPN }

var _ SystemStatus = iosTunnel{}

func (t iosTunnel) Runner() core.Runner { return t.vpn }

func (iosTunnel) Binary() (string, error) { return BuiltinBinary, nil }

func (iosTunnel) Version(context.Context) (string, error) { return iosvpn.CoreVersion, nil }

func (iosTunnel) Validate(_ context.Context, _, config string) error {
	return iosvpn.Validate(config)
}

func (t iosTunnel) ControllerAddress() string { return t.vpn.ControllerAddress() }

func (t iosTunnel) Up(ctx context.Context) (bool, error) { return t.vpn.Up(ctx) }

var _ LastEnd = iosTunnel{}

func (t iosTunnel) LastEnd() error { return t.vpn.LastEnd() }

var _ EndNotices = iosTunnel{}

func (t iosTunnel) SetEndNotices(on bool) { t.vpn.SetEndNotices(on) }

var _ Permission = iosTunnel{}

func (t iosTunnel) VPNState(ctx context.Context) (VPNState, error) {
	st, err := t.vpn.State(ctx)
	switch {
	case err != nil:
		return VPNMissing, err
	case st == iosvpn.StateOn:
		return VPNReady, nil
	case st == iosvpn.StateOff:
		return VPNOff, nil
	}
	return VPNMissing, nil
}

func (t iosTunnel) AskVPN(ctx context.Context) (bool, error) { return t.vpn.Ask(ctx) }

func (t iosTunnel) EnableVPN(ctx context.Context) error { return t.vpn.Enable(ctx) }

func (t iosTunnel) OpenVPNSettings(ctx context.Context) error { return t.vpn.OpenSettings(ctx) }
