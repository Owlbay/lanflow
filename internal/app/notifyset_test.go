package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// TestNotifySwitchCategories: every category has a switch, on by default, but
// for the one whose notices the system never tells.
func TestNotifySwitchCategories(t *testing.T) {
	all := []NoticeCategory{CategoryConn, CategorySubs, CategoryAsks}
	for _, c := range append(all, NoCategory) {
		s := defaultSettings()
		if !NotifyOn(s, c) {
			t.Errorf("%s is off by default", c)
		}
		SetNotify(&s, c, false)
		for _, d := range all {
			if NotifyOn(s, d) != (d != c) {
				t.Errorf("%s off: %s is %v", c, d, NotifyOn(s, d))
			}
		}
		SetNotify(&s, c, true)
		if s.Notify != (model.NotifySettings{}) {
			t.Errorf("%s on again: %+v", c, s.Notify)
		}
	}
	for _, e := range eventRows {
		if e.system && notifySwitch(&model.Settings{}, e.category) == nil {
			t.Errorf("%s has no switch", e.id)
		}
	}
}

// TestFileCloseWindow: a file that has closeWindow is taken at its word, and of
// one that has not closeToTray counts, where this machine's own word contradicts
// it. The two agree in the end.
func TestFileCloseWindow(t *testing.T) {
	const hides, quits = model.CloseHides, model.CloseQuits
	set := func(w string, tray bool) model.Settings {
		s := defaultSettings()
		s.CloseWindow, s.CloseToTray = w, tray
		return s
	}
	for _, c := range []struct {
		name        string
		file, local model.Settings
		want        string
	}{
		{"it quits, not having closeToTray", set(quits, true), set(hides, true), quits},
		{"the same again", set(quits, true), set(quits, false), quits},
		{"it hides, closeToTray left as it was", set(hides, false), set(quits, false), hides},
		{"the same again", set(hides, false), set(hides, true), hides},
		{"without it, not chosen", set("", true), set("", true), ""},
		{"without it, the same", set("", true), set(hides, true), hides},
		{"without it, quits", set("", false), set(hides, true), quits},
		{"without it, hides", set("", true), set(quits, false), hides},
		{"not known", set("bogus", true), set(hides, true), hides},
	} {
		if got := FileSettings(c.file, c.local); got.CloseWindow != c.want || got.CloseToTray != (c.want != quits) {
			t.Errorf("%s: %q, %v, want %q", c.name, got.CloseWindow, got.CloseToTray, c.want)
		}
	}
	// settings.json from before.
	for data, want := range map[string]string{`{"CloseToTray":true}`: "", `{"CloseToTray":false}`: quits} {
		s := defaultSettings()
		if err := json.Unmarshal([]byte(data), &s); err != nil {
			t.Fatal(err)
		}
		if got := normalizeSettings(s).CloseWindow; got != want {
			t.Errorf("%s: %q, want %q", data, got, want)
		}
	}
}

// chooseClose stores w as 关闭窗口时, "" being that of a new installation.
func chooseClose(t *testing.T, s *Service, w string) {
	t.Helper()
	was := s.Settings()
	in := was
	in.SetCloseWindow(w)
	if err := s.UpdateSettings(was, in); err != nil {
		t.Fatal(err)
	}
}

// TestCloseWindowFiles: loading a file over and over, and importing it, comes to
// what it says each time, whatever this machine had, and to what the preview of
// the interface for agents goes by.
func TestCloseWindowFiles(t *testing.T) {
	const hides, quits = model.CloseHides, model.CloseQuits
	h := newHarness(t, nil)
	// A whole file as Lanflow writes it, of which one line was changed.
	whole := func(was, now string) string {
		chooseClose(t, h.s, was)
		text := string(h.s.encodeExport(false))
		line := "closeWindow: " + was
		if !strings.Contains(text, line) {
			t.Fatalf("no %q in\n%s", line, text)
		}
		return strings.Replace(text, line, "closeWindow: "+now, 1)
	}
	for _, c := range []struct{ name, text, local, want string }{
		{"only closeWindow, quits", "format: 1\nsettings:\n  closeWindow: quit\n", hides, quits},
		{"only closeWindow, quits already", "format: 1\nsettings:\n  closeWindow: quit\n", quits, quits},
		{"only closeWindow, hides", "format: 1\nsettings:\n  closeWindow: tray\n", quits, hides},
		{"edited to quit", whole(hides, quits), hides, quits},
		{"edited to hide", whole(quits, hides), quits, hides},
		{"older version, hides", "format: 1\nsettings:\n  closeToTray: true\n", hides, hides},
		{"older version, not chosen", "format: 1\nsettings:\n  closeToTray: true\n", "", ""},
		{"older version, quits", "format: 1\nsettings:\n  closeToTray: false\n", hides, quits},
	} {
		path := filepath.Join(t.TempDir(), "lanflow.yaml")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		for name, load := range map[string]func() error{
			"load":   func() error { _, err := h.s.ApplyConfigFile(path, false); return err },
			"import": func() error { _, err := h.s.importSettingsBytes("lanflow.yaml", []byte(c.text)); return err },
		} {
			chooseClose(t, h.s, c.local)
			for i := range 4 {
				if err := load(); err != nil {
					t.Fatalf("%s: %s %d: %v", c.name, name, i+1, err)
				}
				if s := h.s.Settings(); s.CloseWindow != c.want || s.CloseToTray != (c.want != quits) {
					t.Errorf("%s: %s %d: %q, %v, want %q", c.name, name, i+1, s.CloseWindow, s.CloseToTray, c.want)
				}
			}
		}
	}
}

// TestCloseWindowPutBack: a load that fails later on has the user not have
// chosen again.
func TestCloseWindowPutBack(t *testing.T) {
	h := newHarness(t, nil)
	doc := syncfile.Doc{Settings: defaultSettings()}
	doc.Settings.CloseWindow = model.CloseQuits
	plan, err := h.s.planDoc(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.applyPlanSettings(plan, false); err != nil {
		t.Fatal(err)
	}
	if w := h.s.Settings().CloseWindow; w != model.CloseQuits {
		t.Fatalf("loaded %q", w)
	}
	h.s.undoPlanSettings(plan)
	if s := h.s.Settings(); s.CloseWindow != "" || !s.CloseToTray {
		t.Errorf("put back %q, %v", s.CloseWindow, s.CloseToTray)
	}
}

// TestCloseWindowStored: the service keeps the answer, over a start and against
// a synced file that does not know it.
func TestCloseWindowStored(t *testing.T) {
	h := newHarness(t, nil)
	if w := h.s.Settings().CloseWindow; w != "" {
		t.Fatalf("a new installation has chosen %q", w)
	}
	was := h.s.Settings()
	in := was
	in.SetCloseWindow(model.CloseHides)
	if err := h.s.UpdateSettings(was, in); err != nil {
		t.Fatal(err)
	}
	if s, err := loadSettings(h.dir); err != nil || s.CloseWindow != model.CloseHides || !s.CloseToTray {
		t.Fatalf("stored %q, %v (%v)", s.CloseWindow, s.CloseToTray, err)
	}
	old := h.s.Settings()
	old.CloseWindow = ""
	plan, err := h.s.planDoc(syncfile.Doc{Settings: old})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(plan.changed, "settings") {
		t.Error("a file without it changes the settings")
	}
}

// TestNotifyIsLocal: which notifications this machine shows is not in the
// synced file, and one does not change it.
func TestNotifyIsLocal(t *testing.T) {
	local := defaultSettings()
	SetNotify(&local, CategoryConn, false)
	if got := syncfile.KeepLocal(defaultSettings(), local); got.Notify != local.Notify {
		t.Errorf("%+v", got.Notify)
	}
}

// TestVPNNoticesFollowSwitch: the VPN's own process notifies of its end only
// with 连接中断, from the start on and as that is changed.
func TestVPNNoticesFollowSwitch(t *testing.T) {
	h := newHarness(t, nil)
	var told []bool
	h.s.d.vpnNotices = func(on bool) { told = append(told, on) }
	h.s.tellVPNNotices()
	for _, on := range []bool{false, true} {
		was := h.s.Settings()
		in := was
		SetNotify(&in, CategoryConn, on)
		if err := h.s.UpdateSettings(was, in); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(told, []bool{true, false, true}) {
		t.Errorf("told %v", told)
	}
}

// TestAndroidChannelsLooked: which channels are off is looked at with the
// permissions, and only a change is told.
func TestAndroidChannelsLooked(t *testing.T) {
	was := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(was) })
	h := newHarness(t, nil)
	host := &fakeAndroidHost{}
	h.s.d.android = host
	changes := make(chan struct{}, 16)
	t.Cleanup(h.s.OnChange(func(tp Topic) {
		if tp == TopicPerms && h.s.AndroidChannelsOff().SubsOff {
			changes <- struct{}{}
		}
	}))
	host.mu.Lock()
	host.channels = model.AndroidChannels{SubsOff: true}
	host.mu.Unlock()
	h.s.RecheckPermissions()
	if !waitFor(func() bool { return len(changes) > 0 }) {
		t.Fatal("not told")
	}
	if got := h.s.AndroidChannelsOff(); got != (model.AndroidChannels{SubsOff: true}) {
		t.Errorf("%+v", got)
	}
}
