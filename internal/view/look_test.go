package view

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

type lookCase struct {
	name string
	w, h int
	opts Options
	in   [4]float32 // the system's insets
}

var lookCases = []lookCase{
	{"desktop", DefaultWidth, DefaultHeight, Options{Mac: true, Sync: true}, [4]float32{}},
	{"tablet", 834, 1210, Options{Mobile: true, Sync: true}, [4]float32{24, 0, 20, 0}},
	{"phone", 402, 874, Options{Mobile: true, Sync: true}, [4]float32{62, 0, 34, 0}},
}

// lookWin is a window whose shell changes the appearance of a system that the
// test plays. What the change posts runs between frames, as with a real window
// (Window.Update).
type lookWin struct {
	*testing.T
	api app.API
	s   *Shell
	tt  *ui.Tester

	night   bool // the system's own appearance
	dark    bool // what it shows
	applied []string
	bars    []string // what a phone's bars were given
	posted  []func()
	jobs    []func() // saves under way, with hold
	do      func(c *ui.Context)
	scale   float32 // pixels a DIP, of shot
}

// lookScale is the scale the windows draw at: under the race detector, where
// pixels are what these tests spend their time on, a sixteenth of them. The
// tests without it, as on Windows, see them all.
func lookScale() float32 {
	if raceEnabled {
		return 0.25
	}
	return 1
}

// draws has w draw at a scale from now on.
func (w *lookWin) draws(scale float32) {
	w.scale = scale
	w.tt.SetScale(scale)
}

// at is the color of m, a shot, at x, y in DIPs.
func (w *lookWin) at(m *image.RGBA, x, y float32) color.RGBA {
	return m.RGBAAt(int(x*w.scale), int(y*w.scale))
}

// lookAPI is an API whose saves of the settings go through saving first.
type lookAPI struct {
	app.API
	saving func() error
	saved  func()
	gone   bool // there is no service: nothing is read
}

func (f *lookAPI) Settings() model.Settings {
	if f.gone {
		return model.Settings{}
	}
	return f.API.Settings()
}

func (f *lookAPI) UpdateSettings(base, next model.Settings) error {
	if f.saving != nil {
		if err := f.saving(); err != nil {
			return err
		}
	}
	err := f.API.UpdateSettings(base, next)
	if f.saved != nil {
		f.saved()
	}
	return err
}

// lookStill is an API that stands still: the fake's rules go on being hit, and
// when they were, the time it and its connections are connected for, when its exits were measured and the hours of
// its traffic are the clock's, not the Tester's.
type lookStill struct {
	app.API
	mu    sync.Mutex // pages read from goroutines, too
	rules []model.Rule
	exits []model.ExitRoute
	stats map[string]model.TrafficStats
}

func (f *lookStill) Rules() []model.Rule {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rules == nil {
		f.rules = f.API.Rules()
		for i := range f.rules {
			f.rules[i].HitAt = time.Time{}
		}
	}
	return f.rules
}

func (f *lookStill) ExitRoutes() []model.ExitRoute {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.exits == nil {
		f.exits = f.API.ExitRoutes()
	}
	return f.exits
}

func (f *lookStill) TrafficStats(rangeKey string) model.TrafficStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, ok := f.stats[rangeKey]
	if !ok {
		if f.stats == nil {
			f.stats = map[string]model.TrafficStats{}
		}
		st = f.API.TrafficStats(rangeKey)
		f.stats[rangeKey] = st
	}
	return st
}

func (f *lookStill) Connections() []model.Connection { return startless(f.API.Connections()) }

func (f *lookStill) ClosedConnections() []model.Connection {
	return startless(f.API.ClosedConnections())
}

func startless(conns []model.Connection) []model.Connection {
	conns = slices.Clone(conns)
	for i := range conns {
		conns[i].Start = time.Time{}
	}
	return conns
}

func (f *lookStill) Status() model.Status {
	st := f.API.Status()
	st.StartedAt = time.Time{}
	return st
}

func newLook(t *testing.T, lc lookCase, dark bool) *lookWin {
	t.Helper()
	return newLookAt(t, fake.NewInstant(), lc, dark, time.Now())
}

func newLookAt(t *testing.T, api app.API, lc lookCase, dark bool, now time.Time) *lookWin {
	t.Helper()
	w := &lookWin{T: t, api: api, night: dark, dark: dark}
	w.s = New(api, lc.opts)
	t.Cleanup(w.s.Close)
	w.s.appearance = func(a string) { w.applied = append(w.applied, a) }
	w.s.env.Look.Software = true
	w.s.env.Look.Post = func(fn func()) { w.posted = append(w.posted, fn) }
	w.s.env.Look.Bars = func(l *env.Look) {
		if l == nil {
			w.bars = append(w.bars, "free")
		} else {
			w.bars = append(w.bars, map[bool]string{false: "light", true: "dark"}[l.Dark])
		}
	}
	w.tt = ui.NewTesterWith(func(c *ui.Context) {
		w.s.View(c)
		if do := w.do; do != nil {
			w.do = nil
			do(c)
		}
	}, lc.w, lc.h, ui.TesterOptions{Dark: dark, Now: now})
	w.draws(lookScale())
	w.tt.SetInsets(lc.in[0], lc.in[1], lc.in[2], lc.in[3])
	w.tt.Frame()
	return w
}

// settle runs what the shell posted, and has the system follow the app.
func (w *lookWin) settle() {
	for range 9 {
		fns := w.posted
		w.posted = nil
		for _, fn := range fns {
			fn()
		}
		w.s.mu.Lock()
		posted := len(w.s.pending) > 0 && len(fns) == 0
		w.s.mu.Unlock()
		if posted {
			w.tt.Frame()
		}
		dark := w.night
		if n := len(w.applied); n > 0 && w.applied[n-1] != "system" {
			dark = w.applied[n-1] == "dark"
		}
		if dark != w.dark {
			w.dark = dark
			w.tt.SetDark(dark)
		} else if !posted && len(fns) == 0 {
			return
		}
	}
	w.Fatal("does not settle")
}

// run lets d go by, frame by frame.
func (w *lookWin) run(d time.Duration) {
	w.settle()
	for ; d > 0; d -= 16 * time.Millisecond {
		pass(w.tt, 16*time.Millisecond)
		w.settle()
	}
}

// choose changes to an appearance as a page does, at x, y.
func (w *lookWin) choose(appearance string, x, y float32) {
	w.Helper()
	w.tt.Move(x, y)
	w.do = func(c *ui.Context) {
		w.s.env.ChangeLook(c, env.LookFrom{}, appearance)
	}
	w.tt.Frame()
	w.settle()
}

// themePage shows 设置 › 主题配置, which on a phone is behind a list.
func (w *lookWin) themePage() {
	w.Helper()
	w.s.navigate(env.Settings, "theme")
	w.tt.Frame()
	if _, ok := w.tt.AccessByRole(ui.RoleRadio, i18n.T("深色")); !ok {
		click(w.T, w.tt, i18n.T("主题配置"))
	}
	w.run(600 * time.Millisecond)
}

// languageMenu opens the menu of 语言 in 设置 › 常规.
func (w *lookWin) languageMenu() {
	w.Helper()
	w.s.navigate(env.Settings, "general")
	w.tt.Frame()
	w.run(600 * time.Millisecond)
	click(w.T, w.tt, i18n.Autonym(i18n.ZH))
}

// option is where an appearance is in 设置 › 主题配置.
func (w *lookWin) option(label string) ui.Point {
	w.Helper()
	b, ok := w.tt.AccessByRole(ui.RoleRadio, i18n.T(label))
	if !ok {
		w.Fatalf("no %s: %q", label, w.tt.Texts())
	}
	return ui.Point{X: b.Bounds.X + b.Bounds.W/2 + 5, Y: b.Bounds.Y + b.Bounds.H/2 - 3}
}

func (w *lookWin) changing(want bool) {
	w.Helper()
	if got := w.s.env.Look.Changing(); got != want {
		w.Fatalf("changing %v, want %v; applied %q", got, want, w.applied)
	}
}

func (w *lookWin) shot() *image.RGBA {
	m := *w.tt.Image()
	m.Pix = slices.Clone(m.Pix)
	return &m
}

// shows fails unless the window is, to the pixel, one that was dark, or light,
// all along; prepare brings that to the same state.
func (w *lookWin) shows(lc lookCase, dark bool, prepare func(ref *lookWin)) {
	w.Helper()
	ref := newLookAt(w.T, w.api, lc, dark, w.tt.Now())
	prepare(ref)
	ref.run(400 * time.Millisecond)
	w.run(400 * time.Millisecond)
	got, want := w.shot(), ref.shot()
	bad, box := differ(got, want, nil)
	if bad > 0 && nearly(got, want) {
		// Redrawing only what changed may round a color the other way. Drawn
		// whole, both are the same.
		for _, x := range []*lookWin{w, ref} {
			x.tt.SetScale(2 * x.scale)
			x.tt.SetScale(x.scale)
		}
		got, want = w.shot(), ref.shot()
		bad, box = differ(got, want, nil)
	}
	if bad > 0 {
		saveShot(w.T, "got", got)
		saveShot(w.T, "want", want)
		w.Errorf("dark=%v: %d pixels are not as drawn in it, in %v", dark, bad, box)
	}
}

// nearly reports whether no channel of a pixel is more than one step of 255
// apart in a and b, which are of one size.
func nearly(a, b *image.RGBA) bool {
	for i, v := range a.Pix {
		if w := b.Pix[i]; max(v, w)-min(v, w) > 1 {
			return false
		}
	}
	return true
}

// differ counts the pixels in, or all, that a and b do not share.
func differ(a, b *image.RGBA, in func(x, y int) bool) (bad int, box image.Rectangle) {
	r := a.Bounds()
	if r != b.Bounds() {
		return r.Dx() * r.Dy(), r
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if (in == nil || in(x, y)) && a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				bad++
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bad, box
}

// saveShot writes m to the directory in LOOK_OUT, if set.
func saveShot(t *testing.T, name string, m image.Image) {
	dir := os.Getenv("LOOK_OUT")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, strings.ReplaceAll(t.Name()+"-"+name, "/", "_")+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, m); err != nil {
		t.Fatal(err)
	}
}

// circle finds the circle from in m by its edge: how far out the new look
// goes, and how far in the old one.
func circle(m, was, end *image.RGBA, from ui.Point, in func(x, y int) bool) (inner, outer float64) {
	outer = math.Inf(1)
	for y := range m.Rect.Dy() {
		for x := range m.Rect.Dx() {
			a, b := was.RGBAAt(x, y), end.RGBAAt(x, y)
			if a == b || !in(x, y) {
				continue
			}
			r := math.Hypot(float64(x)+.5-float64(from.X), float64(y)+.5-float64(from.Y))
			switch m.RGBAAt(x, y) {
			case b:
				inner = max(inner, r)
			case a:
				outer = min(outer, r)
			}
		}
	}
	return inner, outer
}

// Half way the new look is in the circle and the old one around it, as it was
// before the click: no slider on its way, no switch dimmed by the save.
func TestLookCircle(t *testing.T) {
	for _, lc := range lookCases {
		t.Run(lc.name, func(t *testing.T) {
			w := newLook(t, lc, false)
			w.draws(1) // the edge of the circle is found to the pixel
			w.themePage()
			w.s.env.Go = func(fn func()) { w.jobs = append(w.jobs, fn) }
			from := w.option("深色")
			seg, _ := w.tt.AccessByRole(ui.RoleRadio, i18n.T("深色"))
			w.tt.Move(from.X, from.Y)
			w.run(100 * time.Millisecond)
			light := w.shot()
			w.tt.ClickAt(from.X, from.Y)
			w.settle()
			w.changing(true)
			if !slices.Equal(w.applied, []string{"dark"}) || len(w.jobs) != 1 {
				t.Fatalf("applied %q, %d saves", w.applied, len(w.jobs))
			}
			mids := map[time.Duration]*image.RGBA{}
			for at := time.Duration(0); at <= 320*time.Millisecond; at += 16 * time.Millisecond {
				mids[at] = w.shot()
				w.run(16 * time.Millisecond)
			}
			w.run(time.Second)
			w.changing(false)
			end := w.shot() // still being saved, as on the way
			// The slider goes on in the new look.
			slider := image.Rect(int(seg.Bounds.X-3*seg.Bounds.W), int(seg.Bounds.Y)-4, int(seg.Bounds.X+2*seg.Bounds.W), int(seg.Bounds.Y+seg.Bounds.H)+4)
			still := func(x, y int) bool { return !image.Pt(x, y).In(slider) }
			last := 0.0
			for _, at := range []time.Duration{96, 192, 288} {
				m := mids[at*time.Millisecond]
				saveShot(t, fmt.Sprint(int(at)), m)
				inner, outer := circle(m, light, end, from, still)
				if inner-outer > 3 || inner <= last {
					t.Fatalf("%d ms: the new look goes out to %.1f, the old one in to %.1f; before %.1f", at, inner, outer, last)
				}
				last = inner
				dist := func(x, y int) float64 {
					return math.Hypot(float64(x)+.5-float64(from.X), float64(y)+.5-float64(from.Y))
				}
				if bad, box := differ(m, light, func(x, y int) bool { return dist(x, y) > inner+2 }); bad > 0 {
					t.Errorf("%d ms: %d pixels outside the circle are not the old look, in %v", at, bad, box)
				}
				if bad, box := differ(m, end, func(x, y int) bool { return dist(x, y) < inner-3 && still(x, y) }); bad > 0 {
					t.Errorf("%d ms: %d pixels in the circle are not the new look, in %v", at, bad, box)
				}
			}
			for _, job := range w.jobs {
				job()
			}
			if got := w.api.Settings().Appearance; got != "dark" {
				t.Fatalf("saved %q", got)
			}
			if want := []string{"light", "dark", "free"}; !slices.Equal(w.bars, want) {
				t.Errorf("the bars got %q, want %q", w.bars, want)
			}
		})
	}
}

// Every page, and what may lie over it, ends as drawn in the look it changed
// to: there and back.
func TestLookSwitchMatches(t *testing.T) {
	if raceEnabled {
		t.Skip("many whole windows; TestLookCircle runs the same code")
	}
	open := map[string]func(w *lookWin){
		"menu": func(w *lookWin) {
			w.languageMenu()
		},
		"dialog": func(w *lookWin) {
			w.s.navigate(env.Settings, "")
			w.s.env.Confirm("标题", "正文", "好", true, func() {})
			w.tt.Frame()
		},
		"search": func(w *lookWin) {
			w.s.OpenSearch()
			w.tt.Frame()
			w.tt.SetFocused(false) // no caret, which blinks
		},
	}
	for _, p := range env.Order {
		open[string(p)] = func(w *lookWin) {
			w.s.navigate(p, "")
			w.tt.Frame()
		}
	}
	for _, lc := range lookCases {
		for name, prepare := range open {
			t.Run(lc.name+"/"+name, func(t *testing.T) {
				w := newLookAt(t, &lookStill{API: fake.NewInstant()}, lc, false, time.Now())
				prepare(w)
				w.tt.Move(1, 1)
				w.run(400 * time.Millisecond)
				for _, dark := range []bool{true, false} {
					w.choose(map[bool]string{false: "light", true: "dark"}[dark], 1, 1)
					w.changing(true)
					w.run(520 * time.Millisecond)
					w.changing(false)
					w.shows(lc, dark, func(ref *lookWin) { prepare(ref); ref.tt.Move(1, 1) })
				}
			})
		}
	}
}

// The menu, what dims the page and a mark that grows in take the new look with
// the page.
func TestLookNoColorTransitions(t *testing.T) {
	lc := lookCases[0]
	for name, prepare := range map[string]func(w *lookWin){
		"menu":   func(w *lookWin) { w.languageMenu() },
		"dialog": func(w *lookWin) { w.s.OpenSearch(); w.tt.Frame(); w.tt.SetFocused(false) },
		"node": func(w *lookWin) {
			if err := w.api.SelectProxy("自动选择", "香港 02"); err != nil {
				t.Fatal(err)
			}
			w.s.navigate(env.Proxies, "自动选择")
			w.tt.Frame()
			w.tt.Frame()
			if _, ok := w.tt.AccessByRole(ui.RoleImage, i18n.T("当前")); !ok {
				t.Fatal("no mark on the node in use")
			}
		},
	} {
		w := newLook(t, lc, false)
		prepare(w)
		w.run(700 * time.Millisecond)
		w.night = true
		w.settle()
		w.changing(false)
		first := w.shot()
		w.run(700 * time.Millisecond)
		if bad, box := differ(first, w.shot(), nil); bad > 0 {
			t.Errorf("%s: %d pixels take their time, in %v", name, bad, box)
		}
	}
}

func TestLookAtOnce(t *testing.T) {
	lc := lookCases[0]
	settings := func(w *lookWin) { w.s.navigate(env.Settings, ""); w.tt.Frame() }
	t.Run("system", func(t *testing.T) {
		w := newLook(t, lc, false)
		settings(w)
		w.night = true
		w.settle()
		w.changing(false)
		w.shows(lc, true, settings)
	})
	t.Run("another window", func(t *testing.T) {
		w := newLook(t, lc, false)
		_ = app.EditSettings(w.api, func(s *model.Settings) { s.Appearance = "dark" })
		w.settle()
		w.changing(false)
		if !w.dark || w.applied[len(w.applied)-1] != "dark" {
			t.Errorf("does not follow the settings: %q", w.applied)
		}
	})
	t.Run("less motion", func(t *testing.T) {
		w := newLook(t, lc, false)
		w.tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		w.choose("dark", 300, 300)
		w.changing(false)
		if !w.dark || w.api.Settings().Appearance != "dark" {
			t.Errorf("dark %v, saved %q", w.dark, w.api.Settings().Appearance)
		}
	})
	t.Run("no GPU", func(t *testing.T) {
		w := newLook(t, lc, false)
		w.s.env.Look.Software = false
		w.choose("dark", 300, 300)
		w.changing(false)
		if !w.dark {
			t.Error("stays light")
		}
	})
	t.Run("too large", func(t *testing.T) {
		w := newLook(t, lc, false)
		w.draws(1)
		w.tt.SetSize(8300, 400)
		w.choose("dark", 300, 300)
		w.changing(false)
		if !w.dark {
			t.Error("stays light")
		}
	})
	t.Run("nothing changes", func(t *testing.T) {
		w := newLook(t, lc, true)
		w.choose("dark", 300, 300)
		if w.s.env.Look.Busy() {
			t.Error("still remembers the choice")
		}
		w.night = false
		w.choose("system", 300, 300) // the system's is light: it spreads
		w.changing(true)
		w.run(time.Second)
		w.choose("light", 300, 300)
		w.choose("system", 300, 300)
		w.run(32 * time.Millisecond) // the look is known at once
		if w.s.env.Look.Busy() {
			t.Error("still remembers the choice of the system's look")
		}
		w.night = true
		w.settle()
		w.changing(false)
	})
	t.Run("nothing changes on a phone", func(t *testing.T) {
		w := newLook(t, lookCases[2], true)
		w.choose("system", 300, 300) // which tells of a change later, if at all
		w.changing(true)
		w.run(300 * time.Millisecond)
		if w.s.env.Look.Busy() {
			t.Error("still remembers the choice of the system's look")
		}
	})
}

func TestLookInterrupted(t *testing.T) {
	lc := lookCases[2]
	start := func(t *testing.T, api app.API) *lookWin {
		w := newLookAt(t, api, lc, false, time.Now())
		w.themePage()
		w.choose("dark", 300, 243)
		w.run(150 * time.Millisecond)
		w.changing(true)
		return w
	}
	onTheme := func(ref *lookWin) { ref.themePage(); ref.tt.Move(300, 243) }
	t.Run("again", func(t *testing.T) {
		w := start(t, fake.NewInstant())
		w.choose("light", 100, 700)
		w.changing(true)
		// It starts over what the window shows: the circle there was.
		if m := w.shot(); w.at(m, 300, 160).R > 100 || w.at(m, 5, 5).R < 100 || w.at(m, 395, 860).R < 100 {
			saveShot(t, "again", m)
			t.Error("the first circle jumps")
		}
		for _, a := range []string{"dark", "light", "dark", "light", "dark"} {
			w.run(60 * time.Millisecond)
			w.choose(a, 200, 400)
			w.changing(true)
		}
		w.tt.Move(300, 243)
		w.run(200 * time.Millisecond)
		w.shows(lc, true, onTheme)
		w.changing(false)
		if got := w.bars[len(w.bars)-1]; got != "free" {
			t.Errorf("the bars got %q", w.bars)
		}
	})
	t.Run("turned", func(t *testing.T) {
		w := start(t, fake.NewInstant())
		w.tt.SetSize(lc.h, lc.w)
		w.settle()
		w.changing(false)
		w.tt.SetSize(lc.w, lc.h)
		w.run(200 * time.Millisecond)
		w.shows(lc, true, onTheme)
	})
	t.Run("hidden", func(t *testing.T) {
		w := start(t, fake.NewInstant())
		w.tt.SetWindowHidden(true)
		w.changing(false)
		w.tt.SetWindowHidden(false)
		w.run(200 * time.Millisecond)
		w.shows(lc, true, onTheme)
	})
	t.Run("in the background", func(t *testing.T) {
		w := start(t, fake.NewInstant())
		w.s.SetBackground(true)
		w.settle()
		w.changing(false)
	})
	t.Run("dialog", func(t *testing.T) {
		w := start(t, fake.NewInstant())
		ask := func(w *lookWin) {
			w.s.env.Confirm("标题", "正文", "好", false, func() {})
			w.tt.Frame()
		}
		ask(w)
		if !w.tt.HasText("正文") {
			t.Fatal("no dialog over the change")
		}
		w.changing(true)
		w.run(200 * time.Millisecond)
		w.shows(lc, true, func(ref *lookWin) { onTheme(ref); ask(ref) })
	})
	t.Run("save fails", func(t *testing.T) {
		api := &lookAPI{API: fake.NewInstant()}
		api.saving = func() error { return errors.New("磁盘已满") }
		w := newLookAt(t, api, lc, false, time.Now())
		w.themePage()
		p := w.option("深色")
		w.tt.ClickAt(p.X, p.Y)
		w.run(time.Second)
		w.changing(false)
		if w.dark || !w.tt.HasText("外观没有保存") {
			t.Errorf("dark %v: %q", w.dark, w.tt.Texts())
		}
		if want := []string{"dark", "system"}; !slices.Equal(w.applied, want) {
			t.Errorf("applied %q, want %q", w.applied, want)
		}
	})
}

// While choices are being saved, the settings tell what was stored before:
// the window, and what offers another choice, stay with the last one, and go
// by the settings once all are done.
func TestLookWhileSaving(t *testing.T) {
	mobile.SetLook(mobile.Material) // for its menu
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	type slow struct {
		*lookWin
		api     *lookAPI
		entered chan struct{} // a save began
		answer  chan error    // ends it
	}
	start := func(t *testing.T, lc lookCase) *slow {
		w := &slow{api: &lookAPI{API: fake.NewInstant()}, entered: make(chan struct{}, 9), answer: make(chan error)}
		_ = app.EditSettings(w.api.API, func(s *model.Settings) { s.Appearance = "light" })
		w.lookWin = newLookAt(t, w.api, lc, false, time.Now())
		w.draws(sketchScale)
		w.api.saving = func() error { w.entered <- struct{}{}; return <-w.answer }
		w.s.env.Go = func(fn func()) { go fn() }
		return w
	}
	next := func(w *slow) {
		w.Helper()
		select {
		case <-w.entered:
		case <-time.After(20 * time.Second):
			w.Fatal("nothing is being saved")
		}
	}
	end := func(w *slow, err error, dark bool, stored string) {
		w.Helper()
		w.answer <- err
		w.s.env.WaitLook(20 * time.Second)
		w.run(time.Second)
		if got := w.api.Settings().Appearance; w.dark != dark || got != stored || len(w.entered) > 0 {
			w.Errorf("dark %v, stored %q, want %v and %q; applied %q, %d more saves", w.dark, got, dark, stored, w.applied, len(w.entered))
		}
		if w.s.env.LookUnsaved() || w.s.env.Look.Busy() {
			w.Error("still remembers the choice")
		}
	}
	broken := errors.New("磁盘已满")

	inSettings := func(w *slow, label string) {
		w.Helper()
		if w.s.Page() != env.Settings {
			w.themePage()
		}
		p := w.option(label)
		w.tt.ClickAt(p.X, p.Y)
		w.run(700 * time.Millisecond)
	}
	inMenu := func(w *slow, label string) {
		w.Helper()
		w.s.navigate(env.Overview, "")
		w.tt.Frame()
		openPhoneMore(w.T, w.tt)
		w.run(400 * time.Millisecond)
		click(w.T, w.tt, i18n.T(label))
		w.run(time.Second)
	}
	// The search has no choice of its own: it goes to the one after now.
	inSearch := func(w *slow, label string) {
		w.Helper()
		w.s.OpenSearch()
		w.tt.Frame()
		w.tt.Type(i18n.T("切换主题"))
		w.run(300 * time.Millisecond)
		if !w.tt.HasText(" → " + i18n.T(label)) {
			w.Fatalf("does not go to %s: %q", label, w.tt.Texts())
		}
		w.tt.Key(0, ui.KeyEnter)
		w.run(time.Second)
	}

	android := lookCase{w: 390, h: 844, opts: Options{Mobile: true, Sync: true}, in: [4]float32{24, 0, 0, 0}}
	// The race detector makes these slow: it sees every way to choose, and
	// every outcome, but not each with each.
	run := func(t *testing.T, name, outcome string, fn func(t *testing.T)) {
		if raceEnabled && (name == "settings") == (outcome == "") {
			return
		}
		t.Run(name+outcome, fn)
	}
	for name, tc := range map[string]struct {
		lc            lookCase
		first, second func(w *slow, label string)
	}{
		"settings":             {lookCases[0], inSettings, inSettings},
		"menu":                 {android, inMenu, inMenu},
		"search":               {lookCases[0], inSearch, inSearch},
		"settings, the search": {lookCases[0], inSettings, inSearch},
		"menu, settings":       {android, inMenu, inSettings},
	} {
		// From light to dark, and on while that is being saved: back, but for
		// the search, which goes on to the system's, light here.
		back, stored := "浅色", "light"
		if strings.HasSuffix(name, "search") {
			back, stored = "跟随系统", "system"
		}
		twice := func(t *testing.T) *slow {
			w := start(t, tc.lc)
			tc.first(w, "深色")
			next(w)
			w.s.onChange(app.TopicSettings) // of something else
			w.run(50 * time.Millisecond)
			if !w.dark || w.api.Settings().Appearance != "light" {
				t.Fatalf("dark %v, stored %q while dark is being saved", w.dark, w.api.Settings().Appearance)
			}
			tc.second(w, back)
			if w.dark {
				t.Fatalf("the second choice is lost: applied %q", w.applied)
			}
			return w
		}
		run(t, name, "", func(t *testing.T) {
			w := twice(t)
			w.answer <- nil
			next(w)
			w.run(50 * time.Millisecond)
			if w.dark || w.api.Settings().Appearance != "dark" {
				t.Fatalf("dark %v while the second is being saved over %q", w.dark, w.api.Settings().Appearance)
			}
			end(w, nil, false, stored)
		})
		run(t, name, ", first fails", func(t *testing.T) {
			w := twice(t)
			w.answer <- broken
			next(w)
			end(w, nil, false, stored)
		})
		run(t, name, ", second fails", func(t *testing.T) {
			w := twice(t)
			w.answer <- nil
			next(w)
			end(w, broken, true, "dark")
			if !w.tt.HasText("外观没有保存") {
				t.Errorf("does not tell: %q", w.tt.Texts())
			}
		})
	}
	t.Run("many", func(t *testing.T) {
		w := start(t, lookCases[0])
		inSettings(w, "深色")
		next(w)
		more := []string{"浅色", "深色", "跟随系统", "浅色", "深色"}
		if raceEnabled {
			more = more[3:]
		}
		for _, l := range more {
			inSettings(w, l)
		}
		w.answer <- nil
		next(w)
		end(w, nil, true, "dark")
	})
	t.Run("changed elsewhere", func(t *testing.T) {
		w := start(t, lookCases[0])
		inSettings(w, "深色")
		next(w)
		// Another window's choice is stored right after this one, before this
		// window hears that its own is through.
		w.api.saved = func() {
			_ = app.EditSettings(w.api.API, func(s *model.Settings) { s.Appearance = "light" })
		}
		end(w, nil, false, "light")
	})
	t.Run("changed elsewhere before it is stored", func(t *testing.T) {
		w := start(t, lookCases[0])
		_ = app.EditSettings(w.api.API, func(s *model.Settings) { s.Appearance = "dark" })
		w.settle()
		w.choose("dark", 300, 300) // what the settings read say already
		next(w)
		_ = app.EditSettings(w.api.API, func(s *model.Settings) { s.Appearance = "light" })
		end(w, nil, true, "dark")
	})
	t.Run("the app quits", func(t *testing.T) {
		w := start(t, lookCases[0])
		w.choose("dark", 300, 300)
		next(w)
		w.do = func(c *ui.Context) { w.s.env.ChangeLook(c, env.LookFrom{Out: time.Second}, "system") }
		w.tt.Frame() // still to wait for what it was chosen in
		go func() { w.answer <- nil; w.answer <- nil }()
		w.s.Close()
		if got := w.api.Settings().Appearance; got != "system" {
			t.Errorf("stored %q", got)
		}
	})
}

// Without the service nothing is stored, nor are the settings read: the window
// goes back to what it had, not to the system's look.
func TestLookNoService(t *testing.T) {
	api := &lookAPI{API: fake.NewInstant()}
	w := newLookAt(t, api, lookCases[0], true, time.Now()) // the system's is dark
	w.draws(sketchScale)
	_ = app.EditSettings(api.API, func(s *model.Settings) { s.Appearance = "light" })
	w.settle()
	api.gone = true
	api.saving = func() error { return errors.New("连接已断开") }
	w.applied = nil
	w.choose("dark", 300, 300)
	w.run(time.Second)
	if want := []string{"dark", "light"}; !slices.Equal(w.applied, want) || !w.tt.HasText("外观没有保存") {
		t.Errorf("applied %q, want %q; %q", w.applied, want, w.tt.Texts())
	}
	if got := w.s.env.Appearance(); got != "light" {
		t.Errorf("offers what follows %q", got)
	}
	w.applied = nil
	w.s.onChange(app.TopicSettings)
	w.run(50 * time.Millisecond)
	if len(w.applied) > 0 {
		t.Errorf("applied %q without the settings", w.applied)
	}
	api.gone = false // back, with another look stored meanwhile
	_ = app.EditSettings(api.API, func(s *model.Settings) { s.Appearance = "dark" })
	w.run(50 * time.Millisecond)
	if !slices.Contains(w.applied, "dark") {
		t.Errorf("applied %q with the service back", w.applied)
	}
}

// The page keeps its place, a field its text, and what is clicked half way
// lands.
func TestLookKeepsState(t *testing.T) {
	w := newLookAt(t, &lookStill{API: fake.NewInstant()}, lookCases[0], false, time.Now())
	w.draws(sketchScale)
	w.s.navigate(env.Rules, "")
	w.run(700 * time.Millisecond)
	w.tt.Scroll(700, 600, 0, 240)
	w.run(700 * time.Millisecond)
	texts := strings.Join(w.tt.Texts(), "|")
	w.choose("dark", 900, 100)
	w.run(130 * time.Millisecond)
	w.changing(true)
	if got := strings.Join(w.tt.Texts(), "|"); got != texts {
		t.Error("another part of the page half way")
	}
	w.run(time.Second)
	if got := strings.Join(w.tt.Texts(), "|"); got != texts {
		t.Error("another part of the page in the end")
	}
	// Far from the circle, on what still shows the old look.
	w.choose("light", 1100, 700)
	w.run(50 * time.Millisecond)
	click(t, w.tt, i18n.T("概览"))
	if w.s.Page() != env.Overview {
		t.Errorf("the click is lost: %s", w.s.Page())
	}
	w.changing(true)
	w.run(time.Second)

	w.s.OpenSearch()
	w.tt.Frame()
	w.run(300 * time.Millisecond)
	w.tt.Type("代")
	w.choose("dark", 1100, 20)
	w.run(100 * time.Millisecond)
	w.changing(true)
	w.tt.Type("理")
	w.run(time.Second)
	if w.s.pal.query != "代理" {
		t.Errorf("query %q", w.s.pal.query)
	}
}

// Where the user chooses it, but for 设置 (TestLookCircle): the search and
// Android's menu are gone before the old look's picture is taken.
func TestLookChosenIn(t *testing.T) {
	// centre is where a look's first circles are.
	near := func(w *lookWin, m *image.RGBA, dark bool, x, y float32) bool { return (w.at(m, x, y).R < 100) == dark }
	t.Run("search, a click", func(t *testing.T) {
		w := newLook(t, lookCases[0], false)
		_ = app.EditSettings(w.api, func(s *model.Settings) { s.Appearance = "light" })
		w.settle()
		w.s.OpenSearch()
		w.tt.Frame()
		w.tt.Type(i18n.T("切换主题"))
		w.run(500 * time.Millisecond)
		at, _ := w.tt.Find(i18n.T("切换主题"))
		click(t, w.tt, i18n.T("切换主题"))
		w.run(100 * time.Millisecond)
		w.changing(false)
		if w.dark || w.api.Settings().Appearance != "light" {
			t.Error("does not wait for the search to go")
		}
		w.run(250 * time.Millisecond)
		w.changing(true)
		m := w.shot()
		saveShot(t, "mid", m)
		if !near(w, m, true, at.X+at.W/2, at.Y+at.H/2+20) || !near(w, m, false, DefaultWidth-3, 3) {
			t.Error("does not start at the click")
		}
		w.run(time.Second)
		if w.api.Settings().Appearance != "dark" || w.tt.HasText("已切换主题") {
			t.Errorf("saved %q; %q", w.api.Settings().Appearance, w.tt.Texts())
		}
	})
	t.Run("search, a key", func(t *testing.T) {
		w := newLook(t, lookCases[0], false)
		_ = app.EditSettings(w.api, func(s *model.Settings) { s.Appearance = "light" })
		w.settle()
		w.tt.Move(300, 600)
		w.s.OpenSearch()
		w.tt.Frame()
		w.tt.Type(i18n.T("切换主题"))
		w.tt.Key(0, ui.KeyEnter)
		w.run(350 * time.Millisecond)
		w.changing(true)
		if m := w.shot(); !near(w, m, true, DefaultWidth-3, 3) || !near(w, m, false, 300, 600) {
			saveShot(t, "mid", m)
			t.Error("does not start in the corner")
		}
	})
	t.Run("a tablet's search", func(t *testing.T) {
		w := newLook(t, lookCases[1], true) // to 浅色, from the system's dark
		w.s.OpenSearch()
		w.tt.SetInsets(24, 0, 336, 0)
		w.tt.Type(i18n.T("切换主题"))
		w.run(500 * time.Millisecond)
		click(t, w.tt, i18n.T("切换主题"))
		w.run(300 * time.Millisecond)
		if !w.dark {
			t.Error("does not wait for the keyboard")
		}
		w.tt.SetInsets(24, 0, 20, 0)
		w.run(200 * time.Millisecond)
		if !w.dark {
			t.Error("does not wait for the keyboard to be out")
		}
		w.run(150 * time.Millisecond)
		w.changing(true)
	})
	t.Run("Android's menu", func(t *testing.T) {
		mobile.SetLook(mobile.Material)
		t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
		w := newLook(t, lookCase{w: 390, h: 844, opts: Options{Mobile: true, Sync: true}, in: [4]float32{24, 0, 0, 0}}, false)
		openPhoneMore(t, w.tt)
		w.run(400 * time.Millisecond)
		at, _ := w.tt.Find(i18n.T("深色"))
		click(t, w.tt, i18n.T("深色"))
		w.run(300 * time.Millisecond)
		w.changing(true)
		m := w.shot()
		saveShot(t, "mid", m)
		if !near(w, m, true, at.X+at.W/2, at.Y+at.H/2+20) || !near(w, m, false, 5, 830) {
			t.Error("does not start at the finger")
		}
		if got := w.api.Settings().Appearance; got != "dark" {
			t.Errorf("saved %q", got)
		}
	})
}

// TestLookStartsWhereChosen: a look the user points at spreads from there,
// though a key gave the control its focus, or one is held whose release an
// input method kept; one chosen by a key, from the corner.
func TestLookStartsWhereChosen(t *testing.T) {
	type step struct {
		what string
		do   func(w *lookWin) (at ui.Point) // where it is to start
		dark bool
	}
	tap := func(w *lookWin, label string) ui.Point {
		w.Helper()
		at := w.option(label)
		w.tt.ClickAt(at.X, at.Y)
		return at
	}
	corner := func(lc lookCase) ui.Point { return ui.Point{X: float32(lc.w) - 3, Y: 3} }
	check := func(t *testing.T, w *lookWin, lc lookCase, steps []step) {
		var pointed ui.Point
		for _, st := range steps {
			at := st.do(w)
			other := corner(lc)
			if at == other {
				other = pointed
			}
			pointed = at
			// The new look comes to where it starts before it comes to other.
			var here, there bool
			for range 60 {
				m := w.shot()
				is := func(p ui.Point) bool { return (w.at(m, p.X, p.Y).R < 100) == st.dark }
				if here, there = is(at), is(other); here || there {
					break
				}
				w.run(16 * time.Millisecond)
			}
			if !here || there {
				saveShot(t, st.what, w.shot())
				t.Errorf("%s: does not start at %v", st.what, at)
			}
			w.run(time.Second)
			w.changing(false)
		}
	}
	for _, lc := range lookCases {
		t.Run(lc.name, func(t *testing.T) {
			w := newLook(t, lc, false)
			w.themePage()
			off := func(p ui.Point) ui.Point { return ui.Point{X: p.X, Y: p.Y + 24} } // beside the control
			check(t, w, lc, []step{
				{"a key is held", func(w *lookWin) ui.Point { w.tt.KeyDown(ui.KeyN); return off(tap(w, "深色")) }, true},
				{"by a key", func(w *lookWin) ui.Point { w.tt.Key(0, ui.KeyLeft); return corner(lc) }, false},
				{"after a key", func(w *lookWin) ui.Point { return off(tap(w, "深色")) }, true},
			})
		})
	}
	t.Run("search", func(t *testing.T) {
		lc := lookCases[0]
		w := newLook(t, lc, false)
		_ = app.EditSettings(w.api, func(s *model.Settings) { s.Appearance = "light" })
		w.settle()
		w.s.OpenSearch()
		w.tt.Frame()
		w.tt.Type(i18n.T("切换主题"))
		w.tt.KeyDown(ui.KeyN)
		for range 20 { // to the row
			if w.tt.Focused(i18n.T("切换主题")) {
				break
			}
			w.tt.Key(0, ui.KeyTab)
		}
		if !w.tt.Focused(i18n.T("切换主题")) {
			t.Fatal("the row never has the focus")
		}
		check(t, w, lc, []step{{"a click", func(w *lookWin) ui.Point {
			r, _ := w.tt.Find(i18n.T("切换主题"))
			click(t, w.tt, i18n.T("切换主题"))
			return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2 + 20}
		}, true}})
	})
	t.Run("Android's menu", func(t *testing.T) {
		mobile.SetLook(mobile.Material)
		t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
		lc := lookCase{w: 390, h: 844, opts: Options{Mobile: true, Sync: true}, in: [4]float32{24, 0, 0, 0}}
		w := newLook(t, lc, false)
		check(t, w, lc, []step{
			{"a key is held", func(w *lookWin) ui.Point {
				w.tt.KeyDown(ui.KeyN)
				openPhoneMore(t, w.tt)
				w.run(400 * time.Millisecond)
				r, _ := w.tt.Find(i18n.T("深色"))
				click(t, w.tt, i18n.T("深色"))
				return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2 + 20}
			}, true},
			{"by a key", func(w *lookWin) ui.Point {
				openPhoneMore(t, w.tt)
				w.run(400 * time.Millisecond)
				w.tt.Move(284, 212) // where the last one was chosen
				w.tt.Key(0, ui.KeyDown)
				w.tt.Key(0, ui.KeyEnter)
				return corner(lc)
			}, false},
		})
	})
}
