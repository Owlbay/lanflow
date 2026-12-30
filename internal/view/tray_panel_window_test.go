package view

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// newFitter is MyGo's: what measures the content of a window that takes its
// size (mygo.FlyoutOptions.FitContent).
//
//go:linkname newFitter github.com/egoist/mygo/ui.newFitter
func newFitter(widths func() (min, max float64), tell func(width, height float64)) unsafe.Pointer

// trayWindow is the window of the tray's panel: it takes the height of what is
// in it, a frame later.
type trayWindow struct {
	tt       *ui.Tester
	at, want int
}

func trayFlyout(tt *ui.Tester) *trayWindow {
	_, h := windowSize(tt)
	w := &trayWindow{tt: tt, at: int(h)}
	w.want = w.at
	f := newFitter(func() (float64, float64) { return trayPanelWidth, trayPanelWidth }, func(_, h float64) {
		w.want = min(max(int(h+0.999), trayPanelMinH), trayPanelMaxH)
	})
	field := reflect.ValueOf(tt).Elem().FieldByName("rt").Elem().FieldByName("fit")
	*(*unsafe.Pointer)(field.Addr().UnsafePointer()) = f
	return w
}

func (w *trayWindow) follow() (changed bool) {
	if w.at == w.want {
		return false
	}
	w.at = w.want
	w.tt.SetSize(trayPanelWidth, w.at)
	return true
}

// fit draws until the height does not change any more.
func (w *trayWindow) fit(t *testing.T) {
	t.Helper()
	for range 20 {
		if w.tt.Frame(); !w.follow() {
			return
		}
	}
	t.Fatalf("the window does not settle, at %d", w.at)
}

// run has d go by, and calls each after each frame.
func (w *trayWindow) run(d time.Duration, each func()) {
	for ; d > 0; d -= 16 * time.Millisecond {
		w.follow()
		pass(w.tt, 16*time.Millisecond)
		if each != nil {
			each()
		}
	}
}

func trayState(name string) traySnap {
	return traySnaps[slices.IndexFunc(traySnaps, func(sh traySnap) bool { return sh.name == name })]
}

func trayFocused(tt *ui.Tester) (ui.AccessInfo, bool) {
	all := tt.AccessAll()
	if i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Focused }); i >= 0 {
		return all[i], true
	}
	return ui.AccessInfo{}, false
}

// trayOSes are the systems whose panels differ; "" is macOS, linux X11,
// windows-top a taskbar at the top of the screen.
var trayOSes = []string{"", "windows", "windows-top", "linux", "wayland"}

// trayOnScreen is where y in a window h high is on the screen: under what it
// hangs from, over it on Windows, around the middle on X11.
func trayOnScreen(goos string, y, h float32) float32 {
	switch goos {
	case "windows":
		return y - h
	case "linux":
		return y - h/2
	}
	return y
}

// TestTrayPanelMenuRoom: the menus are drawn in the panel's window, which is
// high enough for all of their items however little the panel has to say, and
// takes its height again after them. The button they open from stays where it
// is on the screen, in each frame.
//
// Not each state is tried with each language, size and system, which takes a
// minute: all states on all systems once, then those with the least room.
func TestTrayPanelMenuRoom(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	all := []string{"no-subscription", "stopped", "starting", "error-port", "missing", "running"}
	for _, tc := range []struct {
		scale  float32
		lang   string
		states []string
		oses   []string
	}{
		{1, i18n.ZH, all, []string{"", "windows"}},
		{1, i18n.ZH, []string{"no-subscription", "running"}, []string{"linux", "wayland", "windows-top"}},
		{1, i18n.JA, []string{"no-subscription", "error-port", "running"}, []string{"windows"}}, // the longest words
		{1.5, i18n.EN, []string{"no-subscription", "stopped"}, []string{"", "windows"}},
		{2, i18n.ZH, []string{"no-subscription", "error-port"}, []string{"", "windows", "linux"}},
		{2, i18n.JA, []string{"no-subscription"}, []string{"windows"}},
		{2, i18n.KO, []string{"no-subscription", "running"}, []string{"linux"}},
	} {
		for _, name := range tc.states {
			for _, goos := range tc.oses {
				t.Run(fmt.Sprintf("%s-%s-%g-%s", name, tc.lang, tc.scale, goos), func(t *testing.T) {
					i18n.SetLang(tc.lang)
					sh := trayState(name)
					sh.os, sh.pref = goos, ui.Preferences{TextScale: tc.scale}
					set := sh.set
					sh.set = func(t *testing.T, a *trayAPI) {
						trayState("more-menu").set(t, a) // with 打开抓包
						if set != nil {
							set(t, a)
						}
					}
					trayMenusFit(t, sh)
				})
			}
		}
	}
}

func trayMenusFit(t *testing.T, sh traySnap) {
	_, tt := sh.sketch(t)
	win := trayFlyout(tt)
	win.fit(t)
	before := float32(win.at)
	button := func() float32 {
		b, _ := tt.AccessByRole(ui.RoleButton, i18n.T("打开 Lanflow"))
		return trayOnScreen(sh.os, b.Bounds.Y, float32(win.at))
	}
	was, what := button(), ""
	still := func() {
		t.Helper()
		if by := button() - was; max(by, -by) > 1.5 {
			t.Errorf("%s: in a window %d high the button moved by %.1f", what, win.at, by)
		}
		if sh.name == "no-subscription" { // nor is the rest squeezed until the window follows
			if b, _ := tt.AccessByRole(ui.RoleButton, i18n.T("导入订阅")); b.Bounds.H < 31.9 {
				t.Errorf("%s: in a window %d high what is over the button is at %+v", what, win.at, b.Bounds)
			}
		}
	}
	menu := func(items int) {
		t.Helper()
		h, n := float32(win.at), 0
		var m ui.Rect
		for _, a := range tt.AccessAll() {
			b := a.Bounds
			switch a.Role {
			case ui.RoleMenu:
				m = b
			case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
				if n++; b.H < 34 || b.W < 100 || b.Y < m.Y+5 || b.Y+b.H > m.Y+m.H-5 {
					t.Errorf("%s: %q at %+v in %+v", what, a.Name, b, m)
				}
			}
		}
		if n != items || m.Y < 7 || m.Y+m.H > h-7 {
			t.Errorf("%s: %d items in %+v, the window is %.0f high", what, n, m, h)
		}
		if h > trayPanelMaxH || before > 500 && h != before {
			t.Errorf("%s: the window is %.0f high, and was %.0f", what, h, before)
		}
	}
	closed := func() {
		t.Helper()
		for range 2 { // the first may be for the tooltip of an item
			if slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleMenu }) {
				h := win.at
				tt.Key(0, ui.KeyEscape)
				if win.fit(t); win.at != h {
					t.Errorf("the window cuts off %s as it leaves", what)
				}
				win.run(300*time.Millisecond, still)
			}
		}
		if h := float32(win.at); h != before {
			t.Errorf("after %s the window is %.0f high, and was %.0f", what, h, before)
		}
	}
	what = "⋯"
	trayClick(t, tt, i18n.T("更多"))
	still()
	win.run(300*time.Millisecond, still)
	menu(3)
	high := win.at
	what = "the commands"
	trayClick(t, tt, i18n.T("复制终端代理命令"))
	win.run(300*time.Millisecond, func() {
		still()
		if win.at < high { // it does not shrink and grow again
			t.Errorf("while the commands take the menu's place the window is %d high, and was %d", win.at, high)
		}
	})
	menu(len(shellCommands(7890)))
	closed()
	if sh.name == "no-subscription" {
		return
	}
	what = "the subscriptions"
	trayClick(t, tt, i18n.T("切换订阅"))
	still()
	win.run(300*time.Millisecond, still)
	menu(len(newTrayAPI(t).Subscriptions()))
	closed()
}

// trayNodes has the first group hold n nodes, Tokyo 070, or the first, in use.
func trayNodes(a *trayAPI, n int) {
	a.proxies = func(px *model.ProxySnapshot) {
		var all []string
		for i := range n {
			all = append(all, fmt.Sprintf("Tokyo %03d", i))
			px.Proxies[all[i]] = model.Proxy{Name: all[i], Type: "Shadowsocks", Delay: 42}
		}
		px.Groups[0].All, px.Groups[0].Now = all, all[min(70, n-1)]
	}
}

// TestTrayPanelManySubscriptions: the window grows for a menu only on the side
// the menu opens to, and not at all where the larger one is over the footer.
func TestTrayPanelManySubscriptions(t *testing.T) {
	grew := map[string]bool{}
	counts := []int{2, 6, 8, 9, 10, 12, 14, 20}
	if raceEnabled {
		counts = []int{2, 9, 20}
	}
	for _, goos := range trayOSes {
		for _, nodes := range []int{0, 1, 2, 3, 100} { // 0: the core is stopped
			for _, n := range counts {
				name := fmt.Sprintf("%q, %d nodes, %d subscriptions", goos, nodes, n)
				sh := trayState("running")
				sh.os = goos
				sh.set = func(t *testing.T, a *trayAPI) {
					if trayNodes(a, max(nodes, 1)); nodes == 0 {
						trayCore(model.CoreStopped, "", "")(t, a)
					}
					a.subs = n
				}
				tt := sh.open(t, false)
				win := trayFlyout(tt)
				win.fit(t)
				before := win.at
				trayClick(t, tt, "切换订阅")
				win.run(300*time.Millisecond, nil)
				b, _ := tt.AccessByRole(ui.RoleButton, "打开 Lanflow")
				all := tt.AccessAll()
				i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleMenu })
				if i < 0 {
					t.Errorf("%s: no menu", name)
					continue
				}
				m := all[i]
				up := m.Bounds.Y < b.Bounds.Y
				full := float32(n)*34 < m.Bounds.H
				if win.at != before {
					grew[goos] = true
				}
				switch {
				case (goos == "" || goos == "wayland" || goos == "windows-top") && up && win.at != before:
					t.Errorf("%s: the menu opens up, and the window went from %d to %d", name, before, win.at)
				case up && win.at != before && m.Bounds.Y > 20:
					t.Errorf("%s: the menu begins at %.0f, and the window went from %d to %d", name, m.Bounds.Y, before, win.at)
				case !up && m.Bounds.Y+m.Bounds.H < float32(win.at)-24:
					t.Errorf("%s: the menu ends at %.0f, the window is %d high", name, m.Bounds.Y+m.Bounds.H, win.at)
				case !full && up && m.Bounds.Y > 9, !full && !up && win.at < trayPanelMaxH:
					t.Errorf("%s: the menu is cut at %+v, the window is %d high", name, m.Bounds, win.at)
				}
			}
		}
		if !grew[goos] {
			t.Errorf("%q: no window grew", goos)
		}
	}
}

// TestTrayPanelLocates: a click on the name of the node brings its row into
// sight, whatever has to scroll for it.
func TestTrayPanelLocates(t *testing.T) {
	for _, name := range []string{"running", "tun-install", "everything"} {
		for _, scale := range []float32{1, 1.5, 1.75, 2} {
			for _, other := range []bool{false, true} { // another group's nodes, or the list of groups, show
				t.Run(fmt.Sprintf("%s-%g-%v", name, scale, other), func(t *testing.T) {
					sh := trayState(name)
					sh.pref = ui.Preferences{TextScale: scale}
					set := sh.set
					sh.set = func(t *testing.T, a *trayAPI) {
						if set != nil {
							set(t, a)
						}
						trayNodes(a, 100)
					}
					var p *trayPanel
					prep := sh.prep
					sh.prep = func(t *testing.T, h *panelTestHost, panel *trayPanel, tt *ui.Tester) {
						if p = panel; prep != nil {
							prep(t, h, panel, tt)
						}
					}
					tt := sh.open(t, false)
					win := trayFlyout(tt)
					if other {
						p.showGroups(true)
						tt.Frame()
					}
					tt.Wheel(170, 30, 0, -3000)
					win.run(500*time.Millisecond, nil)
					node, _ := tt.AccessByRole(ui.RoleButton, "当前节点，Tokyo 070")
					if b := node.Bounds; b.H < 20 {
						t.Fatalf("the name of the node is at %+v", b)
					} else {
						tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
					}
					win.run(300*time.Millisecond, nil)
					row, _ := tt.AccessByRole(ui.RoleButton, "Tokyo 070")
					foot, _ := tt.AccessByRole(ui.RoleButton, "打开 Lanflow")
					if b := row.Bounds; b.H < p.rowH-0.5 || b.Y < 0 || b.Y+b.H > foot.Bounds.Y+2.5 {
						t.Errorf("the row is at %+v, over the footer at %.0f", b, foot.Bounds.Y)
					}
					tt.Wheel(170, 30, 0, -3000) // it does not come back by itself
					win.run(2*time.Second, nil)
					if b, _ := tt.AccessByRole(ui.RoleButton, "当前节点，Tokyo 070"); b.Bounds.H < 20 {
						t.Errorf("the panel cannot be scrolled back: %+v", b.Bounds)
					}
				})
			}
		}
	}
}

// TestTrayHangs: which edge of the window stays where it is on Windows.
func TestTrayHangs(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 48, Width: 1920, Height: 1032}
	for _, tc := range []struct {
		what       string
		icon, work mygo.Rectangle
		want       bool
	}{
		{"a taskbar at the top", mygo.Rectangle{X: 1700, Y: 8, Width: 32, Height: 32}, work, true},
		{"at the bottom", mygo.Rectangle{X: 1700, Y: 1040, Width: 32, Height: 32}, mygo.Rectangle{Width: 1920, Height: 1032}, false},
		{"at the left, the icon low", mygo.Rectangle{X: 8, Y: 900, Width: 32, Height: 32}, mygo.Rectangle{X: 48, Width: 1872, Height: 1080}, false},
		{"on a screen above the first", mygo.Rectangle{X: 1700, Y: -1072, Width: 32, Height: 32}, mygo.Rectangle{Y: -1032, Width: 1920, Height: 1032}, true},
		{"an icon that is not known", mygo.Rectangle{}, work, false},
		{"a screen that is not known", mygo.Rectangle{X: 1700, Y: 8, Width: 32, Height: 32}, mygo.Rectangle{}, false},
	} {
		if got := trayHangs(tc.icon, tc.work); got != tc.want {
			t.Errorf("%s: %v", tc.what, got)
		}
	}
}

func TestTrayWayland(t *testing.T) {
	for _, tc := range []struct {
		display, backend string
		want             bool
	}{
		{"wayland-0", "", true}, {"wayland-0", "*", true}, {"", "", false}, {"wayland-0", "x11", false},
		{"wayland-0", "x11,wayland", false}, {"wayland-0", "wayland,x11", true},
	} {
		got := trayWayland(func(k string) string {
			return map[string]string{"WAYLAND_DISPLAY": tc.display, "GDK_BACKEND": tc.backend}[k]
		})
		if got != tc.want {
			t.Errorf("%+v: %v", tc, got)
		}
	}
}

// TestTrayPanelTabOrder: from the switch of the core on, however the panel's
// head looks (specs/tray-panel §4).
func TestTrayPanelTabOrder(t *testing.T) {
	foot := []string{"切换订阅", "更多", "打开 Lanflow", "退出"}
	for _, tc := range []struct {
		state string
		want  []string
		whole bool
	}{
		{"running", append([]string{"内核开关", "当前节点，东京 03", "系统代理", "TUN 模式", "规则",
			"切换代理组，当前 节点选择", "测试延迟", "搜索", "节点选择"}, foot...), true},
		{"stopped", append([]string{"内核开关", "系统代理", "TUN 模式", "规则"}, foot...), true},
		{"error", append([]string{"内核开关", "查看日志", "重试", "系统代理", "TUN 模式", "规则"}, foot...), true},
		{"error-port", append([]string{"内核开关", "换端口", "系统代理", "TUN 模式", "规则"}, foot...), true},
		{"tun-install", []string{"TUN 模式", "取消", "安装并开启", "规则"}, false},
		{"no-subscription", []string{"导入订阅", "更多", "打开 Lanflow", "退出"}, true},
	} {
		tt := trayState(tc.state).open(t, false)
		var got []string
		for range tc.want {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			a, _ := trayFocused(tt)
			got = append(got, a.Name)
		}
		if tc.state == "tun-install" { // which had the focus: its switch was clicked
			got = append([]string{"TUN 模式"}, got[:len(got)-1]...)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.state, got, tc.want)
		}
		if tt.Key(0, ui.KeyTab); tc.whole {
			tt.Frame()
			if a, _ := trayFocused(tt); a.Name != tc.want[0] {
				t.Errorf("%s: %q comes after the last", tc.state, a.Name)
			}
		}
	}
}

// TestTrayPanelLargeText: with too much to say for the height it may have, the
// panel scrolls over its footer. What TUN's helper is comes into view with its
// buttons, and so does whatever Tab leads to.
func TestTrayPanelLargeText(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	stopped := trayState("tun-install")
	stopped.name, stopped.set = "tun-install-stopped", trayCore(model.CoreStopped, "", "")
	states := []traySnap{trayState("running"), trayState("tun-install"), stopped, trayState("tun-reinstall"), trayState("everything")}
	for si, sh := range states {
		langs := []string{i18n.Languages[si%len(i18n.Languages)]}
		scales := []float32{1, 2}
		if sh.name == "everything" || sh.name == "tun-install" {
			langs = i18n.Languages
		}
		if sh.name == "everything" {
			scales = []float32{1, 1.5, 2}
		}
		for _, lang := range langs {
			for _, scale := range scales {
				t.Run(fmt.Sprintf("%s-%s-%g", sh.name, lang, scale), func(t *testing.T) {
					i18n.SetLang(lang)
					sh.pref = ui.Preferences{TextScale: scale}
					_, tt := sh.sketch(t)
					h := trayPanelH(t, tt)
					open, _ := tt.AccessByRole(ui.RoleButton, i18n.T("打开 Lanflow"))
					foot := open.Bounds.Y
					if h > trayPanelMaxH || foot+open.Bounds.H > h || open.Bounds.H < 31.9 {
						t.Fatalf("the window is %.0f high, the footer at %+v", h, open.Bounds)
					}
					shows := func(what string, b ui.Rect, least float32) {
						t.Helper()
						if b.H < least || b.Y < 0 || b.Y+b.H > foot+2.5 {
							t.Errorf("%s is at %+v, over the footer at %.0f", what, b, foot)
						}
					}
					if sh.name != "running" {
						label := "安装并开启"
						if sh.name == "tun-reinstall" {
							label = "重新安装"
						}
						for _, l := range []string{label, "取消"} {
							b, ok := tt.AccessByRole(ui.RoleButton, i18n.T(l))
							if !ok {
								t.Fatalf("no %s", l)
							}
							shows(l, b.Bounds, 32)
						}
					}
					list := func() ui.Rect {
						all := tt.AccessAll()
						i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleList })
						if i < 0 {
							t.Fatal("there is no list of nodes")
						}
						return all[i].Bounds
					}
					if scale == 1 && sh.name != "everything" && sh.name != stopped.name {
						// The nodes give way before the rest scrolls.
						was := list()
						shows("the list of nodes", was, 2*34-1)
						tt.Wheel(170, 20, 0, 3000)
						pass(tt, time.Second)
						if now := list(); now.Y < was.Y-0.5 {
							t.Errorf("the panel scrolls by %.1f, though it could be shorter", was.Y-now.Y)
						}
					}
					seen := map[string]bool{}
					last := "搜索" // the list after it scrolls by itself
					if sh.name == stopped.name {
						last = "规则"
					}
					for range 20 {
						tt.Key(0, ui.KeyTab)
						tt.Frame()
						a, _ := trayFocused(tt)
						shows(fmt.Sprintf("%v %q", a.Role, a.Name), a.Bounds, 15)
						if seen[a.Name] = true; a.Name == i18n.T(last) {
							break
						}
					}
					if !seen[i18n.T("规则")] || !seen[i18n.T(last)] {
						t.Errorf("Tab does not reach what is there: %v", seen)
					}
					if sh.name == stopped.name {
						return
					}
					tt.Wheel(170, 20, 0, 3000) // to its end, with a node or two to choose
					pass(tt, time.Second)
					shows("the list of nodes, scrolled to,", list(), 2*34-1)
				})
			}
		}
	}
}

// trayPortAPI is slow to save the settings, and notes what it is asked.
type trayPortAPI struct {
	*trayAPI
	saving, save chan struct{}
	saveErr      error
	mu           sync.Mutex
	log          []string
}

func (a *trayPortAPI) note(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.log = append(a.log, s)
}

func (a *trayPortAPI) calls() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.log)
}

func (a *trayPortAPI) UpdateSettings(base, next model.Settings) error {
	a.note("save")
	a.saving <- struct{}{}
	<-a.save
	if a.saveErr != nil {
		return a.saveErr
	}
	return a.trayAPI.UpdateSettings(base, next)
}
func (a *trayPortAPI) StartCore() error   { a.note("start"); return nil }
func (a *trayPortAPI) CancelStart() error { a.note("cancel"); return nil }

// TestTrayPanelChangePortCancelled: a start called off while the port is saved
// does not come after all, unless it is asked for again.
func TestTrayPanelChangePortCancelled(t *testing.T) {
	for _, tc := range []struct {
		name string
		taps int
		err  error
		want []string
	}{
		{"wanted", 0, nil, []string{"save", "start"}},
		{"called off", 1, nil, []string{"save", "cancel"}},
		{"not saved", 0, errors.New("磁盘已满"), []string{"save"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &trayPortAPI{trayAPI: newTrayAPI(t), saving: make(chan struct{}, 1), save: make(chan struct{}), saveErr: tc.err}
			a.port = 7892 // 7891 is taken in the fake
			trayCore(model.CoreError, "端口 7890 被占用", model.CoreErrorPort)(t, a.trayAPI)
			h := &panelTestHost{api: a, macOS: true, async: true}
			tr := &tray{h: panelHostAdapter{h}}
			p := newTrayPanel(tr, tr.h)
			tt := ui.NewTester(p.View, trayPanelWidth, trayPanelMaxH)
			trayWait(t, tt, "可改用 7892")
			trayClick(t, tt, "换端口")
			<-a.saving
			tt.Frame()
			for range tc.taps {
				trayTap(t, tt, "内核开关")
			}
			waitUntil(t, func() bool { return len(a.calls()) == 1+tc.taps })
			close(a.save)
			waitUntil(t, func() bool { tt.Frame(); return !traySwitch(t, tt, "内核开关").Mixed })
			if got := a.calls(); !slices.Equal(got, tc.want) {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
}

// TestTrayPanelCaptureFocus: the row of HTTPS decryption goes as it is turned
// off; the focus, if there, goes to the mode under it.
func TestTrayPanelCaptureFocus(t *testing.T) {
	for _, there := range []bool{true, false} {
		a := newTrayAPI(t)
		trayDecrypts(t, a)
		_, _, tt := newTrayState(t, a, "")
		to := "HTTPS 解密"
		if !there {
			to = "系统代理"
		}
		for range 10 {
			if f, _ := trayFocused(tt); f.Name == to {
				break
			}
			tt.Key(0, ui.KeyTab)
			tt.Frame()
		}
		want := to
		if there {
			tt.Key(0, ui.KeySpace)
			want = "规则"
		} else if err := a.SetCapture(false); err != nil {
			t.Fatal(err)
		}
		pass(tt, time.Second)
		tt.Frame()
		if f, _ := trayFocused(tt); a.CaptureStatus().Enabled || f.Name != want {
			t.Errorf("decrypting %v, the focus is on %q, want %q", a.CaptureStatus().Enabled, f.Name, want)
		}
		if a.Settings().Mode != model.ModeRule {
			t.Errorf("the mode is %v", a.Settings().Mode)
		}
		if there {
			tt.Key(0, ui.KeyRight)
			tt.Frame()
			if f, _ := trayFocused(tt); f.Name != "全局" {
				t.Errorf("the arrows lead to %q", f.Name)
			}
		}
	}
}

// TestTrayPanelLinuxControls: on Linux the tray panel shows both the system
// proxy and TUN switches cleanly in each language, including large text scale
// and inline TUN helper install expansion.
func TestTrayPanelLinuxControls(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		tt := trayState("linux").open(t, false)
		if _, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("系统代理")); !ok {
			t.Errorf("%s: missing system proxy switch: %q", lang, tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("TUN 模式")); !ok {
			t.Errorf("%s: missing TUN switch: %q", lang, tt.Texts())
		}
		trayLaidOut(t, tt)

		large := traySnap{
			name: "linux-large-tun",
			os:   "linux",
			pref: ui.Preferences{TextScale: 2},
			prep: trayTaps("TUN 模式"),
		}
		trayLaidOut(t, large.open(t, false))
	}
}

// TestTrayPanelOpensWhileWorking: work that ends as a panel opens does not
// meet one half made. With -race.
func TestTrayPanelOpensWhileWorking(t *testing.T) {
	h := &panelTestHost{api: newTrayAPI(t), macOS: true, async: true}
	tr := &tray{h: panelHostAdapter{h}}
	tr.newPanel()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				tr.work.post(func() {})
				time.Sleep(10 * time.Microsecond)
			}
		}
	}()
	for range 20 {
		p := tr.newPanel()
		time.Sleep(50 * time.Microsecond)
		p.redraw = func() {}
		ui.NewTester(p.View, trayPanelWidth, trayPanelMaxH).Frame()
		if tr.work.shown() != p {
			t.Fatal("the work does not know of the panel")
		}
		p.work.gone(p)
	}
	close(stop)
	<-done
}
