package rpc_test

import (
	"context"
	"testing"

	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// Only the window starts and stops a whole check: no agent does, whatever
// the user answers. The single parts stay open to them.
func TestProbeRunWindowOnly(t *testing.T) {
	h := start(t, func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil })
	for name, c := range map[string]*remote.Client{
		"mcp": h.dial(t, "mcp:claude", false), "ctl": h.dial(t, "ctl", false), "script": h.dialScript(t),
	} {
		if err := c.ProbeAll(model.ProbeDirect, ""); code(err) != rpc.CodeDenied {
			t.Errorf("%s ProbeAll: %v", name, err)
		}
		if err := c.StopProbe(); code(err) != rpc.CodeDenied {
			t.Errorf("%s StopProbe: %v", name, err)
		}
	}
	if p := h.fake.Probe(); len(p.IP) != 0 || len(p.Unlock) != 0 {
		t.Fatalf("an agent started a check: %+v", p)
	}
	if err := h.dial(t, "mcp:claude", false).ProbeIP(model.ProbeDirect, false); err != nil {
		t.Errorf("mcp ProbeIP: %v", err)
	}
	ui := h.dial(t, "ui", false)
	if err := ui.ProbeAll(model.ProbeDirect, ""); err != nil {
		t.Fatal(err)
	}
	if err := ui.StopProbe(); err != nil {
		t.Fatal(err)
	}
	if rep := h.fake.Probe().IP[model.ProbeDirect]; len(rep.Addresses) != 1 {
		t.Errorf("report = %+v", rep)
	}
}

// TestProtocolVersionCoversProbeAll: the 检测 page uses ProbeAll and
// StopProbe alone, so a service from before them must fail the handshake.
func TestProtocolVersionCoversProbeAll(t *testing.T) {
	for _, name := range []string{"ProbeAll", "StopProbe"} {
		if m, ok := rpc.Lookup(name); !ok || m.Level != rpc.LevelUI {
			t.Errorf("%s: %+v, %v", name, m, ok)
		}
	}
	if rpc.ProtocolVersion < 4 {
		t.Fatalf("protocol version %d (3 had no ProbeAll)", rpc.ProtocolVersion)
	}
}
