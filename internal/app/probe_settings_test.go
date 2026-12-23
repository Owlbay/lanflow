package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// allOn is the default: every choice is on.
var allOn = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true,
	NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}

// localProbe is a choice that differs from the default in every field.
var localProbe = model.ProbeSettings{}

func setProbe(t *testing.T, h *harness, p model.ProbeSettings) {
	t.Helper()
	set := h.s.Settings()
	set.Probe = p
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
}

// withProbe adds a probe section to a lanflow.yaml, as a person or another
// program could: Lanflow never writes one.
func withProbe(t *testing.T, yaml []byte) []byte {
	t.Helper()
	out := strings.Replace(string(yaml), "\nsettings:\n", "\nsettings:\n  probe:\n    ipQuery: true\n    dualStack: true\n    history: false\n", 1)
	if out == string(yaml) {
		t.Fatalf("no settings section:\n%s", yaml)
	}
	return []byte(out)
}

func wantNoProbe(t *testing.T, what string, yaml []byte) {
	t.Helper()
	if strings.Contains(string(yaml), "probe:") || strings.Contains(string(yaml), "spamhaus") {
		t.Errorf("%s carries the probe settings:\n%s", what, yaml)
	}
}

// TestProbeDefaultsOn: a new installation, and settings saved before the
// probe section, have everything on; a section that lacks fields gets those
// on; what the user turns off stays off after a restart; and before the first
// check no list is downloaded, no history written and no site asked.
func TestProbeDefaultsOn(t *testing.T) {
	without := func(off func(*model.ProbeSettings)) model.ProbeSettings {
		p := allOn
		off(&p)
		return p
	}
	for name, c := range map[string]struct {
		file string
		want model.ProbeSettings
	}{
		"no section":    {`{"MixedPort": 7899}`, allOn},
		"empty section": {`{"Probe": {}}`, allOn},
		"one field":     {`{"Probe": {"IPPure": false}}`, without(func(p *model.ProbeSettings) { p.IPPure = false })},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if set, err := loadSettings(dir); err != nil || set.Probe != c.want {
			t.Errorf("%s: %+v, %v, want %+v", name, set.Probe, err, c.want)
		}
	}

	for name, file := range map[string]string{
		"new installation": "",
		"old settings":     `{"MixedPort": 7890}`,
	} {
		t.Run(name, func(t *testing.T) {
			st, pub := newSites(), newPublishers()
			h := probeHarnessFrom(t, st, file)
			wireLists(h, st, pub)
			if got := h.s.Settings().Probe; got != allOn {
				t.Fatalf("settings: %+v", got)
			}

			// Everything that happens without a check: the start, reading the
			// page, a change of the settings, the history's housekeeping.
			startCore(t, h)
			h.s.Probe()
			for _, l := range h.s.ProbeLists() {
				if !l.Enabled || l.Updating || !l.UpdatedAt.IsZero() {
					t.Errorf("list before a check: %+v", l)
				}
			}
			if got := wantHistory(t, h, node, 0, 0); !got.Enabled {
				t.Error("history off")
			}
			h.s.pruneHistory()
			set := h.s.Settings()
			set.LogLevel = "warning"
			if err := h.s.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			waitLists(t, h)
			if got := pub.asked(); len(got) != 0 {
				t.Errorf("downloaded before a check: %q", got)
			}
			// Cloudflare is left out: the overview's exit map asks it too.
			hosts := append([]string{hostIpify, hostQuery, hostIPPure}, reachHosts()...)
			if got := st.asked(false, hosts...); len(got) != 0 {
				t.Errorf("asked before a check: %q", got)
			}
			if historyLeft(h.dir) {
				t.Error("history written before a check")
			}
			if _, err := os.Stat(filepath.Join(h.dir, installKeyFile)); !os.IsNotExist(err) {
				t.Errorf("the key was created before a check: %v", err)
			}
			if files, _ := filepath.Glob(filepath.Join(h.dir, ipIntelDir, "*")); len(files) != 0 {
				t.Errorf("files before a check: %q", files)
			}

			// The first check does download and record.
			probeAll(t, h, node)
			var ids []string
			for id := range listURLs {
				ids = append(ids, id)
			}
			if !waitFor(func() bool {
				return !slices.ContainsFunc(h.s.ProbeLists(), func(l model.ProbeList) bool { return l.UpdatedAt.IsZero() })
			}) {
				t.Errorf("lists after a check: %+v", h.s.ProbeLists())
			}
			if got := pub.asked(); len(got) != len(urlsOf(ids...)) {
				t.Errorf("downloaded by the first check: %q", got)
			}
			wantHistory(t, h, node, 1, 1)

			// What the user turns off stays off after a restart.
			want := without(func(p *model.ProbeSettings) { p.IPQuery, p.AppleRelay, p.History = false, false, false })
			setProbe(t, h, want)
			waitLists(t, h)
			h.s.Shutdown()
			s2, err := newServiceWith(h.s.opt, h.s.d)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s2.Shutdown)
			if got := s2.Settings().Probe; got != want {
				t.Errorf("after a restart: %+v, want %+v", got, want)
			}
		})
	}
}

// TestProbeSettingsLocalOnly: no file that leaves this machine carries the
// probe settings, and none that comes in changes them, even one that has a
// probe section. (Agents: the test of the same name in package rpc.)
func TestProbeSettingsLocalOnly(t *testing.T) {
	t.Run("export and import", func(t *testing.T) {
		h := newHarness(t, nil)
		setProbe(t, h, localProbe)
		path := filepath.Join(t.TempDir(), "lanflow.yaml")
		if err := h.s.ExportSettings(path, true); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		wantNoProbe(t, "the export", data)

		data = []byte(strings.Replace(string(withProbe(t, data)), "mixedPort: 7890", "mixedPort: 7899", 1))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.ImportSettings(path); err != nil {
			t.Fatal(err)
		}
		if got := h.s.Settings(); got.MixedPort != 7899 || got.Probe != localProbe {
			t.Fatalf("after the import: port %d, probe %+v", got.MixedPort, got.Probe)
		}
	})

	t.Run("JSON export of earlier versions", func(t *testing.T) {
		h := newHarness(t, nil)
		setProbe(t, h, localProbe)
		path := filepath.Join(t.TempDir(), "old.json")
		old := `{"app": "lanflow", "format": 1, "settings": {"MixedPort": 7911, "Mode": "rule", "Probe": {"IPQuery": true}}}`
		if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.ImportSettings(path); err != nil {
			t.Fatal(err)
		}
		if got := h.s.Settings(); got.MixedPort != 7911 || got.Probe != localProbe {
			t.Fatalf("after the import: port %d, probe %+v", got.MixedPort, got.Probe)
		}
	})

	t.Run(".lanflow file", func(t *testing.T) {
		h, _ := packDevice(t, false)
		setProbe(t, h, localProbe)
		path := filepath.Join(t.TempDir(), "export.lanflow")
		if err := h.s.ExportLanflowPack(path, "", true); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		yaml, items, err := syncfile.UnpackLanflow(raw)
		if err != nil {
			t.Fatal(err)
		}
		wantNoProbe(t, "the .lanflow file", yaml)

		yaml = []byte(strings.Replace(string(withProbe(t, yaml)), "mixedPort: 7890", "mixedPort: 7899", 1))
		if raw, err = syncfile.PackLanflow(yaml, items); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := h.s.ImportLanflowPackPlan(path, "")
		if err != nil {
			t.Fatal(err)
		}
		if res, err := h.s.ImportLanflowPackApply(p.ID, nil); err != nil || len(res.Errors) != 0 {
			t.Fatalf("import: %+v %v", res, err)
		}
		if got := h.s.Settings(); got.MixedPort != 7899 || got.Probe != localProbe {
			t.Fatalf("after the import: port %d, probe %+v", got.MixedPort, got.Probe)
		}
	})

	t.Run("WebDAV backup and restore", func(t *testing.T) {
		h, dav := webdavHarness(t)
		setProbe(t, h, localProbe)
		if err := h.s.BackupNow(); err != nil {
			t.Fatal(err)
		}
		names := dav.names()
		if len(names) != 1 {
			t.Fatalf("remote files = %q", names)
		}
		dav.mu.Lock()
		data := dav.files[names[0]]
		dav.files[names[0]] = withProbe(t, data)
		dav.mu.Unlock()
		wantNoProbe(t, "the backup", data)

		set := h.s.Settings()
		set.MixedPort = 7899
		if err := h.s.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.RestoreBackup(filepath.Base(names[0])); err != nil {
			t.Fatal(err)
		}
		if got := h.s.Settings(); got.MixedPort != 7890 || got.Probe != localProbe {
			t.Fatalf("after the restore: port %d, probe %+v", got.MixedPort, got.Probe)
		}
	})

	t.Run("configuration sync", func(t *testing.T) {
		h, _, dir := syncHarness(t)
		setProbe(t, h, localProbe)
		if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, syncfile.FileName)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		wantNoProbe(t, "the synced file", data)

		// Changing them here is no change to the file.
		setProbe(t, h, model.ProbeSettings{History: true})
		step(h)
		if after, err := os.ReadFile(path); err != nil || string(after) != string(data) {
			t.Fatalf("the synced file was rewritten (%v):\n%s", err, after)
		}

		data = writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
		writeSyncBytes(t, dir, withProbe(t, data))
		step(h)
		mustConfirm(t, h, model.SyncUnverifiedUnsigned) // no passphrase: confirmed by the user
		if got := h.s.Settings(); got.LogLevel != "warning" || got.Probe != (model.ProbeSettings{History: true}) {
			t.Fatalf("after loading the file: log level %q, probe %+v", got.LogLevel, got.Probe)
		}
	})
}

// hookedCore calls during, once, while the core checks a config.
type hookedCore struct {
	coreTools
	during func()
}

func (c *hookedCore) Validate(ctx context.Context, bin, dir, config string) error {
	if fn := c.during; fn != nil {
		c.during = nil
		fn()
	}
	return c.coreTools.Validate(ctx, bin, dir, config)
}

// TestProbeSettingsChangedWhileLoading: what the user turns off while a file
// is being loaded stays off. The file's settings are written with this
// machine's own items as they are then, not as they were when loading began.
func TestProbeSettingsChangedWhileLoading(t *testing.T) {
	before := model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, History: true}
	want := model.ProbeSettings{Registry: true}
	check := func(t *testing.T, h *harness, level string) {
		t.Helper()
		if got := h.s.Settings(); got.Probe != want || got.Feedback.AutoReport || got.LogLevel != level {
			t.Errorf("probe %+v, auto report %v, log level %q; want %+v, false, %q", got.Probe, got.Feedback.AutoReport, got.LogLevel, want, level)
		}
	}
	setUp := func(t *testing.T, h *harness) {
		t.Helper()
		set := h.s.Settings()
		set.Probe, set.Feedback.AutoReport = before, true
		if err := h.s.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
	}
	turnOff := func(set *model.Settings) { set.Probe, set.Feedback.AutoReport = want, false }

	t.Run("a configuration file", func(t *testing.T) {
		h, _, dir := syncHarness(t)
		setUp(t, h)
		doc := buildDoc(h.s.snapshotLocal(), linksPlain)
		doc.Settings.LogLevel = "warning"
		path := filepath.Join(dir, "edited.yaml")
		if err := os.WriteFile(path, syncfile.Encode(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		hooked := false
		h.s.d.core = &hookedCore{coreTools: h.s.d.core, during: func() {
			hooked = true
			base := h.s.Settings()
			next := h.s.Settings()
			turnOff(&next)
			if err := h.s.UpdateSettings(base, next); err != nil {
				t.Error(err)
			}
		}}
		if res, err := h.s.ApplyConfigFile(path, false); err != nil || !res.Applied || !hooked {
			t.Fatalf("applied %v, checked %v: %v", res.Applied, hooked, err)
		}
		check(t, h, "warning")
	})

	// whileWaiting runs fn, which stops at opMu, and changes the settings
	// before it gets on.
	whileWaiting := func(t *testing.T, h *harness, fn func()) {
		t.Helper()
		h.s.opMu.Lock()
		done := make(chan struct{})
		go func() { defer close(done); fn() }()
		time.Sleep(100 * time.Millisecond)
		err := h.s.updateSettings(turnOff)
		h.s.opMu.Unlock()
		<-done
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Run("an import", func(t *testing.T) {
		h, _, _ := syncHarness(t)
		setUp(t, h)
		whileWaiting(t, h, func() {
			if _, err := h.s.importSettingsBytes("x.json", []byte(`{"app":"lanflow","format":1,"settings":{"LogLevel":"warning"}}`)); err != nil {
				t.Error(err)
			}
		})
		check(t, h, "warning")
	})
	t.Run("going back after a failed load", func(t *testing.T) {
		h, _, _ := syncHarness(t)
		setUp(t, h)
		p := &applyPlan{cur: h.s.snapshotLocal()}
		level := p.cur.set.LogLevel
		if err := h.s.updateSettings(func(set *model.Settings) { set.LogLevel = "debug" }); err != nil {
			t.Fatal(err)
		}
		whileWaiting(t, h, func() { h.s.undoPlanSettings(p) })
		check(t, h, level)
	})
}
