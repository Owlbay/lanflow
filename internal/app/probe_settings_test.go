package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// localProbe is a choice that differs from the default in every field.
var localProbe = model.ProbeSettings{NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}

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

// TestProbeSettingsDefaults: settings saved before the probe section get
// the defaults, one that lacks fields gets them for those, and a source
// turned off stays off after a restart.
func TestProbeSettingsDefaults(t *testing.T) {
	def := model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true}
	for name, c := range map[string]struct {
		file string
		want model.ProbeSettings
	}{
		"no section":    {`{"MixedPort": 7899}`, def},
		"empty section": {`{"Probe": {}}`, def},
		"one field":     {`{"Probe": {"IPPure": false}}`, model.ProbeSettings{IPQuery: true, Registry: true, DualStack: true}},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if set, err := loadSettings(dir); err != nil || set.Probe != c.want {
			t.Errorf("%s: %+v, %v, want %+v", name, set.Probe, err, c.want)
		}
	}

	h := newHarness(t, nil)
	if got := h.s.Settings().Probe; got != def {
		t.Fatalf("fresh installation: %+v", got)
	}
	setProbe(t, h, localProbe)
	s2, err := newServiceWith(Options{DataDir: h.dir, LogDir: h.dir, CacheDir: h.dir, ResourceDir: h.dir}, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Shutdown)
	if got := s2.Settings().Probe; got != localProbe {
		t.Fatalf("after a restart: %+v, want %+v", got, localProbe)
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
