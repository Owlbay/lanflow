package view

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// snapshot is one frame to render: a page, an optional navigation arg
// and a preparation step that drives the UI (or the fake) into a state.
type snapshot struct {
	name string
	page env.Page
	arg  string
	prep func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester)

	desktop bool // of what iOS and Android have not: no tablet's
	wide    bool // prep clicks what an iPad mini, upright, has no room for yet
}

// snapshots lists every page plus the key states a design review needs:
// dialogs, empty states, errors, toasts, 检测 in each of its states, the
// stats dimensions and the topology hover (docs/design.md §11). Each page's
// are in snapshot_<page>_test.go.
var snapshots = slices.Concat(
	overviewSnapshots,
	proxiesSnapshots,
	subsSnapshots,
	aggregateSnapshots,
	connsSnapshots,
	captureSnapshots,
	logsSnapshots,
	rulesSnapshots,
	netSnapshots,
	statsSnapshots,
	probeSnapshots,
	settingsSnapshots,
	keySnapshots,
	shellSnapshots,
	noteSnapshots,
	messagesSnapshots,
	moreSnapshots,
)

// longText repeats line n times, numbered, as a long error or log would.
func longText(line string, n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%3d  %s", i, line)
	}
	return b.String()
}

// queueNotice hands n to the shell as the service's notices arrive
// (onChange): the next frame handles it. A notice that becomes a toast
// needs that frame's context; handleNotice(nil, n) shows none.
func queueNotice(s *Shell, n app.Notice) {
	s.mu.Lock()
	s.notices = append(s.notices, n)
	s.mu.Unlock()
}

// settleToast lets a toast finish fading in (200 ms) before the frame.
func settleToast(tt *ui.Tester) {
	tt.Frame()
	pass(tt, 400*time.Millisecond)
	tt.Frame()
}

func clickOnly(key string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) { click(t, tt, i18n.T(key)) }
}

// clickStrip clicks a segment of the strip called name, which may have to be
// scrolled to it.
func clickStrip(name, key string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		strip, ok := tt.AccessByRole(ui.RoleRadioGroup, i18n.T(name))
		if !ok {
			t.Fatalf("no strip %q: %q", i18n.T(name), tt.Texts())
		}
		for range 40 {
			if tt.Click(i18n.T(key)) == nil {
				return
			}
			tt.Scroll(strip.Bounds.X+strip.Bounds.W/2, strip.Bounds.Y+strip.Bounds.H/2, 20, 0)
			tt.Frame()
		}
		click(t, tt, i18n.T(key))
	}
}

// clickSegment clicks a segmented control's segment, not the sidebar's page
// of the same name.
func clickSegment(key string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		label := i18n.T(key)
		info, ok := tt.AccessByRole(ui.RoleRadio, label)
		if !ok {
			t.Fatalf("no segment %q: %q", label, tt.Texts())
		}
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	}
}

// clickScrolled scrolls the content area until text is inside the window,
// then clicks it (settings tabs scroll at the minimum window size).
func clickScrolled(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	drawnFull(tt, func() { envtest.ClickScrolled(t, tt, text) }) // which reads the image's size
}

func clickSwitch(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleSwitch, label)
	if !ok {
		t.Fatalf("no switch %q: %q", label, tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
}

func stopCore(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
}

func snapFirstRun(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.ClearSubscriptions() }

func setMode(m model.Mode) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SetMode(m); err != nil {
			t.Fatal(err)
		}
	}
}

// snapLang has the snapshots in the language of LANFLOW_SNAP_LANG ("en"), and
// returns it, "" for the usual one.
func snapLang(t *testing.T) string {
	lang := os.Getenv("LANFLOW_SNAP_LANG")
	if lang != "" {
		i18n.SetLang(lang)
		t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	}
	return lang
}

// speak has api's settings say the snapshots' language, which each save of
// them brings back.
func speak(t *testing.T, api *fake.Fake, lang string) {
	t.Helper()
	if lang == "" {
		return
	}
	if err := app.EditSettings(api, func(s *model.Settings) { s.Language = lang }); err != nil {
		t.Fatal(err)
	}
}

// snapWindow is a window size to render the snapshots at.
type snapWindow struct {
	name string // in the files' names
	w, h int
}

// writeSnapshots renders list at each size, in light and dark mode, in a
// window open makes, and writes the frames as PNG files to the directory in
// LANFLOW_SNAP_DIR. LANFLOW_SNAP_ONLY limits it to the snapshots whose name
// contains it.
func writeSnapshots(t *testing.T, list []snapshot, sizes []snapWindow, open func(sz snapWindow) (*fake.Fake, *Shell, *ui.Tester)) {
	t.Helper()
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	if dir == "" {
		t.Skip("set LANFLOW_SNAP_DIR to write snapshots")
	}
	only := os.Getenv("LANFLOW_SNAP_ONLY")
	lang := snapLang(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, sz := range sizes {
			for _, sh := range list {
				if !strings.Contains(sh.name, only) || sh.wide && sz.w < 800 {
					continue
				}
				t.Run(sh.name+"-"+sz.name+"-"+theme, func(t *testing.T) {
					api, s, tt := open(sz)
					speak(t, api, lang)
					tt.SetDark(theme == "dark")
					s.navigate(sh.page, sh.arg)
					tt.Frame()
					if sh.prep != nil {
						sh.prep(t, api, s, tt)
						tt.Frame()
					}
					pass(tt, time.Second) // a dialog or a menu is in place
					tt.Frame()
					noChinese(t, tt, lang)
					f, err := os.Create(filepath.Join(dir, sh.name+"-"+sz.name+"-"+theme+".png"))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

// TestSnapshots writes every snapshot at the default and the minimum window
// size (a review aid for layout work; skipped without LANFLOW_SNAP_DIR, see
// writeSnapshots).
func TestSnapshots(t *testing.T) {
	sizes := []snapWindow{{"default", DefaultWidth, DefaultHeight}, {"min", MinWidth, MinHeight}}
	if os.Getenv("LANFLOW_SNAP_LARGE") != "" {
		// A large window, to check that content grows with it.
		sizes = append(sizes, snapWindow{"large", 1680, 1050})
	}
	writeSnapshots(t, snapshots, sizes, func(sz snapWindow) (*fake.Fake, *Shell, *ui.Tester) {
		api, s, tt := newTest(t)
		tt.SetTitleBar(ui.TitleBar{Height: 52})
		tt.SetSize(sz.w, sz.h)
		return api, s, tt
	})
}

// TestTabletSnapshots is TestSnapshots for an iPad on its side and upright,
// and an iPad mini, without what a tablet has not (snapshot.desktop).
func TestTabletSnapshots(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	list := slices.DeleteFunc(slices.Concat(snapshots, vpnSnapshots), func(sh snapshot) bool { return sh.desktop })
	sizes := []snapWindow{{"tablet", 1180, 820}, {"tablet-portrait", 820, 1180}, {"tablet-mini", 744, 1133}}
	writeSnapshots(t, list, sizes, func(sz snapWindow) (*fake.Fake, *Shell, *ui.Tester) {
		return newTabletTest(t, sz.w, sz.h)
	})
}
