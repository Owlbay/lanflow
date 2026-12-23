package rpc_test

import (
	"context"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// Only the window starts and stops a whole check: no agent does, whatever
// the user answers. The single parts stay open to them.
func TestProbeRunWindowOnly(t *testing.T) {
	h := start(t, func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil })
	h.fake.ShowHistory(model.ProbeDirect, fake.HistorySteady)
	for name, c := range map[string]*remote.Client{
		"mcp": h.dial(t, "mcp:claude", false), "ctl": h.dial(t, "ctl", false), "script": h.dialScript(t),
	} {
		if err := c.ProbeAll(model.ProbeDirect, ""); code(err) != rpc.CodeDenied {
			t.Errorf("%s ProbeAll: %v", name, err)
		}
		if err := c.StopProbe(); code(err) != rpc.CodeDenied {
			t.Errorf("%s StopProbe: %v", name, err)
		}
		if err := c.ProbeStability(model.ProbeDirect); code(err) != rpc.CodeDenied {
			t.Errorf("%s ProbeStability: %v", name, err)
		}
		if err := c.ProbeReach(model.ProbeDirect); code(err) != rpc.CodeDenied {
			t.Errorf("%s ProbeReach: %v", name, err)
		}
		if err := c.ClearProbeHistory(); code(err) != rpc.CodeDenied {
			t.Errorf("%s ClearProbeHistory: %v", name, err)
		}
		if got := c.ProbeHistory(model.ProbeDirect); got.Samples != 0 {
			t.Errorf("%s ProbeHistory: %+v", name, got)
		}
		if err := c.UpdateProbeLists(nil); code(err) != rpc.CodeDenied {
			t.Errorf("%s UpdateProbeLists: %v", name, err)
		}
		if got := c.ProbeLists(); len(got) != 0 {
			t.Errorf("%s ProbeLists: %+v", name, got)
		}
	}
	if p := h.fake.Probe(); len(p.IP)+len(p.Unlock)+len(p.Reach)+len(p.Stability) != 0 {
		t.Fatalf("an agent started a check: %+v", p)
	}
	if h.fake.ProbeHistory(model.ProbeDirect).Samples == 0 {
		t.Error("an agent cleared the history")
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
	off := ui.Settings()
	off.Probe.NetworkLists, off.Probe.AppleRelay, off.Probe.SpamhausDROP = false, false, false
	if err := ui.SaveSettings(off); err != nil {
		t.Fatal(err)
	}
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

// The window reads a history that follows the checks, the switch and the
// clearing, in full: also how many networks the records come from, without
// which it could not tell whether the address stayed the same.
func TestProbeHistoryWindow(t *testing.T) {
	h := start(t, nil)
	ui := h.dial(t, "ui", false)
	off := ui.Settings()
	off.Probe.History = false
	if err := ui.SaveSettings(off); err != nil {
		t.Fatal(err)
	}
	if got := ui.ProbeHistory(model.ProbeDirect); got.Enabled || got.Samples != 0 {
		t.Fatalf("history = %+v", got)
	}
	set := ui.Settings()
	set.Probe.History = true
	if err := ui.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if got := ui.ProbeHistory(model.ProbeDirect); !got.Enabled || got.Samples != 0 {
		t.Fatalf("turned on: %+v", got)
	}
	if err := ui.ProbeStability(model.ProbeDirect); err != nil {
		t.Fatal(err)
	}
	if got := ui.ProbeHistory(model.ProbeDirect); got.Valid != 3 || got.DistinctIPv4 != 1 || got.DistinctIPv6 != 0 || got.Networks != 1 {
		t.Errorf("after three rounds: %+v", got)
	}
	if rep := ui.Probe().Stability[model.ProbeDirect]; len(rep.Samples) != 3 || len(rep.Samples[0].IPs) != 1 {
		t.Errorf("rounds = %+v", rep)
	}
	if err := ui.ClearProbeHistory(); err != nil {
		t.Fatal(err)
	}
	h.fake.ShowHistory(model.ProbeDirect, fake.HistoryTwoNetworks)
	if err := ui.ProbeReach(model.ProbeDirect); err != nil { // drops what the window has read
		t.Fatal(err)
	}
	if got := ui.ProbeHistory(model.ProbeDirect); got.Networks != 2 || got.DistinctIPv4 != 2 || got.Recent[0].Family != 4 || got.IPChanges != 0 || len(got.Recent) == 0 {
		t.Errorf("two networks: %+v", got)
	}
	if rep := ui.Probe().Reach[model.ProbeDirect]; rep.Done != 8 {
		t.Errorf("reach = %+v", rep)
	}
}

// TestProtocolVersionCoversProbeAll: the 检测 page uses these methods and
// nothing else for what they do, so a service from before them must fail the
// handshake.
func TestProtocolVersionCoversProbeAll(t *testing.T) {
	for _, name := range []string{"ProbeAll", "StopProbe", "ProbeStability", "ProbeReach", "ProbeLists", "UpdateProbeLists", "ProbeHistory", "ClearProbeHistory"} {
		if m, ok := rpc.Lookup(name); !ok || m.Level != rpc.LevelUI {
			t.Errorf("%s: %+v, %v", name, m, ok)
		}
	}
	if rpc.ProtocolVersion < 4 {
		t.Fatalf("protocol version %d (3 had no ProbeAll)", rpc.ProtocolVersion)
	}
}
