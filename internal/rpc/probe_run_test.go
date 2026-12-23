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
		if err := c.UpdateProbeLists(nil); code(err) != rpc.CodeDenied {
			t.Errorf("%s UpdateProbeLists: %v", name, err)
		}
		if got := c.ProbeLists(); len(got) != 0 {
			t.Errorf("%s ProbeLists: %+v", name, got)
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

// The window sees the lists change with the settings and with an update.
func TestProbeListsWindow(t *testing.T) {
	ui := start(t, nil).dial(t, "ui", false)
	if lists := ui.ProbeLists(); len(lists) != 7 || lists[0].Enabled {
		t.Fatalf("lists = %+v", lists)
	}
	if err := ui.UpdateProbeLists(nil); err == nil {
		t.Error("updated with every list off")
	}
	set := ui.Settings()
	set.Probe.NetworkLists = true
	if err := ui.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	before := ui.ProbeLists()[0]
	if !before.Enabled || before.Entries == 0 {
		t.Fatalf("turned on: %+v", before)
	}
	if err := ui.UpdateProbeLists([]string{before.ID}); err != nil {
		t.Fatal(err)
	}
	if after := ui.ProbeLists()[0]; after.Updating || !after.UpdatedAt.After(before.UpdatedAt) {
		t.Errorf("updated: %+v, before %+v", after, before)
	}
}

// TestProtocolVersionCoversProbeAll: the 检测 page uses these methods and
// nothing else for what they do, so a service from before them must fail the
// handshake.
func TestProtocolVersionCoversProbeAll(t *testing.T) {
	for _, name := range []string{"ProbeAll", "StopProbe", "ProbeLists", "UpdateProbeLists"} {
		if m, ok := rpc.Lookup(name); !ok || m.Level != rpc.LevelUI {
			t.Errorf("%s: %+v, %v", name, m, ok)
		}
	}
	if rpc.ProtocolVersion < 4 {
		t.Fatalf("protocol version %d (3 had no ProbeAll)", rpc.ProtocolVersion)
	}
}
