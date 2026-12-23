package rpc_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
	"lanflow/internal/syncfile"
)

// TestProbeSettingsLocalOnly: no agent changes the probe settings, by a
// patch or through a configuration file, whatever it is allowed. (Files:
// the test of the same name in package app.)
func TestProbeSettingsLocalOnly(t *testing.T) {
	h := start(t, func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil })
	// Some on and some off, so that a change in either direction shows.
	set := h.fake.Settings()
	set.Probe = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true}
	if err := h.fake.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	before := h.fake.Settings().Probe
	sync := filepath.Join(h.dir, "sync")
	if err := os.MkdirAll(sync, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := h.fake.SetConfigSync("folder", sync, ""); err != nil {
		t.Fatal(err)
	}
	other := h.fake.Settings()
	other.Mode, other.Probe = model.ModeGlobal, model.ProbeSettings{History: true, NetworkLists: true}
	yaml := string(syncfile.Encode(syncfile.Doc{Settings: other}))
	if strings.Contains(yaml, "probe:") {
		t.Fatalf("the file carries the probe settings:\n%s", yaml)
	}
	path := filepath.Join(sync, "probe.yaml")
	yaml = strings.Replace(yaml, "\nsettings:\n", "\nsettings:\n  probe:\n    history: true\n    ipQuery: false\n", 1)
	if !strings.Contains(yaml, "probe:") {
		t.Fatal("no settings section")
	}
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]*remote.Client{
		"mcp": h.dial(t, "mcp:claude", false), "ctl": h.dial(t, "ctl", false), "script": h.dialScript(t),
	} {
		for _, patch := range []map[string]any{
			{"Probe": map[string]any{"History": true}},
			{"probe": map[string]any{"ipquery": false}},
			{"Mode": "direct", "Probe": map[string]any{"NetworkLists": true}},
		} {
			for _, dry := range []bool{true, false} {
				var res rpc.PatchResult
				err := c.Conn().CallAPI(context.Background(), "PatchSettings", []any{patch, dry}, &res)
				if code(err) != rpc.CodeInvalidParams || !strings.Contains(err.Error(), "Probe") {
					t.Errorf("%s: patch %v (dry %v): %v", name, patch, dry, err)
				}
			}
		}
		set := h.fake.Settings()
		set.Probe.History = true
		if err := c.SaveSettings(set); err == nil {
			t.Errorf("%s: SaveSettings went through", name)
		}
		if err := c.UpdateSettings(h.fake.Settings(), set); err == nil {
			t.Errorf("%s: UpdateSettings went through", name)
		}
		if _, err := c.ApplyConfigFile(path, false); err != nil {
			t.Errorf("%s: a file whose probe section is ignored: %v", name, err)
		}
		if got := h.fake.Settings(); got.Probe != before || got.Mode == model.ModeDirect {
			t.Fatalf("%s: an agent changed the settings: probe %+v, mode %q", name, got.Probe, got.Mode)
		}
	}
}
