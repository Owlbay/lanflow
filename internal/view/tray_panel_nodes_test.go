package view

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// trayCalls is trayAPI, noting what the list of nodes asks for.
type trayCalls struct {
	*trayAPI
	mu    sync.Mutex
	calls []string
}

func (a *trayCalls) note(s string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, s)
	return nil
}

// took is what was asked for since the last time.
func (a *trayCalls) took() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := strings.Join(a.calls, "; ")
	a.calls = nil
	return s
}

func (a *trayCalls) SelectProxy(group, node string) error {
	return a.note("select " + group + " " + node)
}
func (a *trayCalls) UnfixProxy(group string) error     { return a.note("unfix " + group) }
func (a *trayCalls) TestProxyDelay(node string) error  { return a.note("test " + node) }
func (a *trayCalls) TestGroupDelay(group string) error { return a.note("test all " + group) }
func (a *trayCalls) CancelDelayTests() error           { return a.note("stop") }

// newTrayCalls is a panel over it in a window that takes its height.
func newTrayCalls(t *testing.T, set func(*testing.T, *trayAPI)) (*trayCalls, *trayPanel, *ui.Tester, *trayWindow) {
	t.Helper()
	a := &trayCalls{trayAPI: newTrayAPI(t)}
	if set != nil {
		set(t, a.trayAPI)
	}
	_, p, tt := newTrayPanelTester(t, a, true)
	win := trayFlyout(tt)
	win.fit(t)
	pass(tt, time.Second)
	win.fit(t)
	return a, p, tt, win
}

func trayRowAt(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no row %q: %q", name, tt.Texts())
	}
	return a
}

// trayPick clicks a row of the list by its name, which other texts may say too.
func trayPick(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	b := trayRowAt(t, tt, name).Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
}

func trayListAt(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	all := tt.AccessAll()
	i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleList })
	if i < 0 {
		t.Fatalf("no list: %q", tt.Texts())
	}
	return all[i].Bounds
}

// TestTrayPanelOpensAtCurrentNode: however many nodes there are, the one in use
// shows as the panel opens, whole and with a check. The list then stays where
// it is scrolled to, and nothing is drawn any more.
func TestTrayPanelOpensAtCurrentNode(t *testing.T) {
	for _, tc := range []struct{ of, at, line int }{{300, 200, 2}, {300, 0, 0}, {300, 299, 5}, {4, 3, 3}} {
		_, p, tt, win := newTrayCalls(t, func(_ *testing.T, a *trayAPI) {
			trayNodes(a, tc.of)
			many := a.proxies
			a.proxies = func(px *model.ProxySnapshot) {
				many(px)
				px.Groups[0].Now = px.Groups[0].All[tc.at]
			}
		})
		list := trayListAt(t, tt)
		row := trayRowAt(t, tt, fmt.Sprintf("Tokyo %03d", tc.at))
		if want := list.Y + float32(tc.line)*34; max(row.Bounds.Y-want, want-row.Bounds.Y) > 1 || row.Bounds.H < 33.9 {
			t.Errorf("%d of %d is at %+v in %+v, not on line %d", tc.at, tc.of, row.Bounds, list, tc.line)
		}
		if row.Value != "已选中, 42 毫秒" {
			t.Errorf("%d of %d reads %q", tc.at, tc.of, row.Value)
		}
		if p.locate || tt.FramePending() {
			t.Errorf("%d of %d: still drawing (locate %v)", tc.at, tc.of, p.locate)
		}
		if tc.of < 300 {
			continue
		}
		p.nodeList.ScrollTo(100, ui.Start)
		tt.Frame()
		win.run(2*time.Second, nil)
		if b := trayRowAt(t, tt, "Tokyo 100").Bounds; b.Y < list.Y-1 || b.Y > list.Y+1 {
			t.Errorf("the list does not stay where it was scrolled to: %+v", b)
		}
		if tt.FramePending() {
			t.Error("a frame is asked for though nothing changes")
		}
	}

	// The nodes that come once the core runs are shown alike.
	core := model.CoreStopped
	_, _, tt, win := newTrayCalls(t, func(_ *testing.T, a *trayAPI) {
		trayNodes(a, 300)
		a.edit = func(st *model.Status) { st.Core = core }
	})
	core = model.CoreRunning
	win.fit(t)
	win.fit(t)
	trayRowAt(t, tt, "Tokyo 070")
}

// TestTrayPanelMenuOutside: a click on a node beside an open menu closes that,
// and leaves the node in use alone.
func TestTrayPanelMenuOutside(t *testing.T) {
	a, _, tt, _ := newTrayCalls(t, nil)
	for _, menu := range []string{"更多", "切换订阅"} {
		trayClick(t, tt, menu)
		pass(tt, time.Second)
		if tt.Menu() == nil {
			t.Fatalf("%s opens no menu", menu)
		}
		b := trayRowAt(t, tt, "香港 02").Bounds
		tt.ClickAt(b.X+8, b.Y+b.H/2) // the menus are at the other end, and below
		pass(tt, time.Second)
		if got := a.took(); got != "" || tt.Menu() != nil {
			t.Errorf("%s: a click beside the menu: %q, menu %q", menu, got, tt.Menu())
		}
	}
	trayPick(t, tt, "香港 02")
	if got := a.took(); got != "select 节点选择 香港 02" {
		t.Errorf("the click after that: %q", got)
	}
}

// TestTrayPanelNodeOneClick: a click on a node goes through it, one on its
// delay measures that alone. In a group that chooses by itself a click fixes it
// to the node, and frees it again; one that spreads the traffic only shows.
func TestTrayPanelNodeOneClick(t *testing.T) {
	a, p, tt, _ := newTrayCalls(t, nil)
	for _, tc := range []struct{ click, want string }{
		{"香港 02", "select 节点选择 香港 02"},
		{"测试 香港 02 延迟", "test 香港 02"},
		{"测试延迟", "test all 节点选择"},
	} {
		b := trayRowAt(t, tt, tc.click).Bounds
		tt.ClickAt(b.X+b.W-8, b.Y+b.H/2)
		tt.Frame()
		if got := a.took(); got != tc.want {
			t.Errorf("a click on %s: %q, want %q", tc.click, got, tc.want)
		}
	}

	// A member that is a group shows its node, whose delay it is.
	if err := a.trayAPI.SelectProxy("节点选择", "自动选择"); err != nil {
		t.Fatal(err)
	}
	p.locate = true
	tt.Frame()
	if row := trayRowAt(t, tt, "自动选择"); row.Value != "香港 01, 已选中, 142 毫秒" {
		t.Errorf("a group in the list reads %q", row.Value)
	}
	trayClick(t, tt, "测试 自动选择 延迟")
	if got := a.took(); got != "test 香港 01" {
		t.Errorf("a click on the delay of a group: %q", got)
	}

	fixed, now := "", "香港 01"
	a.proxies = func(px *model.ProxySnapshot) { px.Groups[1].Fixed, px.Groups[1].Now = fixed, now }
	p.selectGroup("自动选择")
	tt.Frame()
	tt.Frame()
	auto := func(want string) {
		t.Helper()
		if got := trayRowAt(t, tt, "自动").Value; got != want {
			t.Errorf("fixed to %q, now %q: 自动 reads %q, want %q", fixed, now, got, want)
		}
	}
	auto("香港 01, 已选中")
	for _, tc := range []struct{ click, want string }{{"自动", ""}, {"香港 02", "select 自动选择 香港 02"}} {
		if trayPick(t, tt, tc.click); a.took() != tc.want {
			t.Errorf("a click on %s does not ask for %q", tc.click, tc.want)
		}
	}
	fixed, now = "香港 02", "香港 02"
	tt.Frame()
	auto("")
	if row := trayRowAt(t, tt, "香港 02"); row.Value != "已固定, 238 毫秒" {
		t.Errorf("the node it is fixed to reads %q", row.Value)
	}
	for _, click := range []string{"香港 02", "自动"} {
		if trayPick(t, tt, click); a.took() != "unfix 自动选择" {
			t.Errorf("a click on %s does not free the group", click)
		}
	}
	now = "香港 01" // the other does not work
	tt.Frame()
	auto("香港 01")
	if row := trayRowAt(t, tt, "香港 02"); !strings.HasPrefix(row.Value, "已固定, 不可用") || !tt.HasText("不可用") {
		t.Errorf("the node that does not work reads %q", row.Value)
	}

	a.proxies = func(px *model.ProxySnapshot) {
		px.Groups[1].Type, px.Groups[1].Now = model.GroupLoadBalance, "香港 01"
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "香港 02"); ok || slices.Contains(tt.Texts(), "自动") {
		t.Errorf("a node of a group that spreads the traffic can be chosen: %q", tt.Texts())
	}
	b, ok := tt.Find("香港 02")
	if !ok {
		t.Fatalf("its nodes do not show: %q", tt.Texts())
	}
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	for _, r := range tt.AccessAll() {
		if strings.Contains(r.Value, "已选中") {
			t.Errorf("%q is marked in it", r.Name)
		}
	}
	if got := a.took(); got != "" {
		t.Errorf("a click on a node of it: %q", got)
	}
}

// TestTrayPanelTestStops: ⚡ gives way to a way to stop, with how far it is.
func TestTrayPanelTestStops(t *testing.T) {
	a, _, tt, _ := newTrayCalls(t, trayTesting)
	if _, ok := tt.AccessByRole(ui.RoleButton, "测试延迟"); ok {
		t.Error("the test can be started again")
	}
	if trayClick(t, tt, "停止 5/13"); a.took() != "stop" {
		t.Error("it does not stop")
	}
	// Another group's nodes, or a single one, are no test of this group.
	a.proxies = func(px *model.ProxySnapshot) { px.TestDone, px.TestTotal = 5, 13 }
	tt.Frame()
	trayRowAt(t, tt, "测试延迟")
	a.proxies = func(px *model.ProxySnapshot) {
		px.TestDone, px.TestTotal = 0, 1
		pr := px.Proxies["香港 01"]
		pr.Testing = true
		px.Proxies["香港 01"] = pr
	}
	tt.Frame()
	trayRowAt(t, tt, "测试延迟")

	// A member that is a group is tested until all of its nodes are, not just
	// the one in use, which may be the first.
	a.proxies = func(px *model.ProxySnapshot) {
		px.TestDone, px.TestTotal = 5, 13
		px.Groups[0].All, px.Groups[0].Now = []string{"自动选择", "DIRECT"}, "自动选择"
		pr := px.Proxies["香港 02"]
		pr.Testing = true
		px.Proxies["香港 02"] = pr
		px.ApplyGroupDelays()
	}
	tt.Frame()
	if trayClick(t, tt, "停止 5/13"); a.took() != "stop" {
		t.Error("the test of a group's nodes does not stop")
	}
}

// TestTrayPanelFits: with all there is to say over them the nodes give up whole
// rows, down to two, and the footer shows. They come back after it.
func TestTrayPanelFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	names := []string{"running", "tun-install", "agent-requests", "decrypting", "everything", "contrast"}
	for ni, name := range names {
		for _, groups := range []bool{false, true} {
			langs := []string{i18n.Languages[ni%len(i18n.Languages)]}
			if name == "everything" {
				langs = i18n.Languages
			}
			for _, lang := range langs {
				t.Run(fmt.Sprintf("%s-%v-%s", name, groups, lang), func(t *testing.T) {
					i18n.SetLang(lang)
					sh := trayState(name)
					set, prep := sh.set, sh.prep
					sh.set = func(t *testing.T, a *trayAPI) {
						if set != nil {
							set(t, a)
						}
						trayMany(t, a)
					}
					sh.prep = func(t *testing.T, h *panelTestHost, p *trayPanel, tt *ui.Tester) {
						if groups {
							p.showGroups(true)
						}
						if prep != nil {
							prep(t, h, p, tt)
						}
					}
					p, tt := sh.sketch(t)
					h := trayPanelH(t, tt)
					n := trayWholeRows(t, p, tt)
					if p.rowH != 34 || name == "running" && !groups && n != 6 || !groups && n < 6 && h+34 <= trayPanelMaxH {
						t.Errorf("%d rows, each %.0f high, show in a window %.0f high", n, p.rowH, h)
					}
					if name == "tun-install" && !groups {
						tt.Key(0, ui.KeyEscape)
						win := trayFlyout(tt)
						win.run(time.Second, nil)
						if got := trayListAt(t, tt).H; got != 6*34 {
							t.Errorf("the list is %.0f high after it", got)
						}
					}
				})
			}
		}
	}
}

// TestTrayPanelTUNAskNoTooltip: with the pointer still on the switch that opened
// the question about TUN no tooltip comes up over it, and one Escape closes the
// question. The tooltip is back once the pointer has left the switch.
func TestTrayPanelTUNAskNoTooltip(t *testing.T) {
	for _, os := range []string{"", "windows"} {
		for _, core := range []model.CoreState{model.CoreRunning, model.CoreStopped} {
			t.Run(fmt.Sprintf("%s-%v", cmp.Or(os, "mac"), core), func(t *testing.T) {
				sh := trayState("tun-install")
				sh.os = os
				sh.set = func(_ *testing.T, a *trayAPI) {
					a.edit = func(st *model.Status) { st.Core = core }
				}
				p, tt := sh.sketch(t)
				win := trayFlyout(tt)
				tip := func(when string, want bool) {
					t.Helper()
					win.run(2*time.Second, nil)
					got := slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleTooltip })
					if got != want {
						t.Errorf("%s: a tooltip shows: %v", when, got)
					}
				}
				if p.tunAsk == nil {
					t.Fatalf("nothing is asked: %q", tt.Texts())
				}
				tip("asked", false)
				said := traySwitch(t, tt, "TUN 模式").Description
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if p.tunAsk != nil {
					t.Error("Escape leaves the question open")
				}
				tip("closed", false)
				tt.Move(1, 1)
				tt.Key(0, ui.KeyTab) // the focus was back at the switch
				tip("left", false)
				b := traySwitch(t, tt, "TUN 模式").Bounds
				tt.Move(b.X+b.W/2, b.Y+b.H/2)
				tip("back", true)
				if d := traySwitch(t, tt, "TUN 模式").Description; d == "" || d != said {
					t.Errorf("the switch was described as %q, not %q", said, d)
				}
			})
		}
	}
}

// trayWholeRows is how many rows the list shows: two at least, each of them
// whole, in a window that is no higher than it may be and has the footer under
// the list.
func trayWholeRows(t *testing.T, p *trayPanel, tt *ui.Tester) int {
	t.Helper()
	h, list := trayPanelH(t, tt), trayListAt(t, tt)
	foot := trayRowAt(t, tt, i18n.T("打开 Lanflow")).Bounds
	if h > trayPanelMaxH || foot.Y+foot.H > h || foot.H < 31.9 || list.Y+list.H > foot.Y {
		t.Errorf("the window is %.0f high, the list at %+v, the footer at %+v", h, list, foot)
	}
	n := int(list.H/p.rowH + 0.5)
	if d := list.H - float32(n)*p.rowH; max(d, -d) > 0.1 || n < trayRowsMin {
		t.Errorf("%.2f rows show in a window %.0f high", list.H/p.rowH, h)
	}
	whole := 0
	for _, a := range tt.AccessAll() {
		if b := a.Bounds; a.Role == ui.RoleListItem && b.H > 0 {
			if whole++; b.H < p.rowH-0.1 || b.Y < list.Y-0.6 || b.Y+b.H > list.Y+list.H+0.6 {
				t.Errorf("the row %q is cut: %+v in %+v", a.Name, b, list)
			}
		}
	}
	if whole != n {
		t.Errorf("%d rows show in room for %d", whole, n)
	}
	return n
}

// TestTrayPanelFitsLines: the same, however high the lines of the font are,
// which sizes of text between the usual ones stand for, and with much to say in
// a low window. What is over the nodes scrolls if need be, to its end.
func TestTrayPanelFitsLines(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for ni, name := range []string{"everything", "contrast"} {
		langs := i18n.Languages
		scales := []float32{1.25, 2}
		if ni == 1 {
			langs = []string{i18n.ZH, i18n.EN}
		}
		for _, lang := range langs {
			for _, scale := range scales {
				t.Run(fmt.Sprintf("%s-%s-%g", name, lang, scale), func(t *testing.T) {
					i18n.SetLang(lang)
					sh := trayState(name)
					sh.pref.TextScale = scale
					p, tt := sh.sketch(t)
					trayWholeRows(t, p, tt)
					tt.Wheel(170, 20, 0, 3000)
					pass(tt, time.Second)
					trayWholeRows(t, p, tt)
					mode, _ := tt.AccessByRole(ui.RoleRadio, i18n.T("规则")) // the last over the nodes
					group := trayRowAt(t, tt, i18n.Tf("切换代理组，当前 %s", "节点选择")).Bounds
					if b := mode.Bounds; b.H < 20 || b.Y+b.H > group.Y {
						t.Errorf("the mode is at %+v, the head of the nodes at %+v", b, group)
					}
				})
			}
		}
	}
}

// TestTrayPanelTopEnds: a line over the card of the nodes says that more of what
// is over it lies below, until it is scrolled to its end.
func TestTrayPanelTopEnds(t *testing.T) {
	sh := trayState("everything")
	sh.os, sh.pref = "windows", ui.Preferences{TextScale: 2} // on a ground of one color
	tt := sh.open(t, false)
	line := func() bool {
		head := trayRowAt(t, tt, "切换代理组，当前 节点选择").Bounds
		k := env.TokensFor(false, false)
		for y := int(head.Y) - 12; y < int(head.Y); y++ {
			if isColor(tt, 4, y, k.Hair.Over(k.Bg)) { // beside the cards
				return true
			}
		}
		return false
	}
	if !line() {
		t.Error("nothing says that there is more")
	}
	tt.Wheel(170, 20, 0, 3000)
	pass(tt, time.Second)
	if line() {
		t.Error("there is still a line at the end")
	}
}

// TestTrayPanelKeyboard: ⌘F searches, the arrows move without choosing, Enter
// chooses, and each Escape closes one thing.
func TestTrayPanelKeyboard(t *testing.T) {
	a, p, tt, win := newTrayCalls(t, func(t *testing.T, a *trayAPI) { trayNodes(a, 100) })
	key := func(mods ui.Modifiers, k ui.Key) {
		tt.Key(mods, k)
		tt.Frame()
	}
	at := func(want string) {
		t.Helper()
		if !p.keysShow || !p.keyed || p.keyAt != want {
			t.Errorf("the keys are at %q (%v, %v), want %q", p.keyAt, p.keyed, p.keysShow, want)
		}
		list, row := trayListAt(t, tt), trayRowAt(t, tt, want).Bounds
		if row.H < 33.9 || row.Y < list.Y-0.6 || row.Y+row.H > list.Y+list.H-33 { // the last line fades
			t.Errorf("%q is at %+v in %+v", want, row, list)
		}
	}

	// In the list, from the node in use on.
	for range 9 {
		key(0, ui.KeyTab)
	}
	at("Tokyo 070")
	for range 5 {
		key(0, ui.KeyDown)
	}
	at("Tokyo 075")
	if said := tt.Announcements(); !slices.Contains(said, "Tokyo 075, 42 毫秒") {
		t.Errorf("said %q", said)
	}
	for range 10 {
		key(0, ui.KeyUp)
	}
	at("Tokyo 065")
	if got := a.took(); got != "" {
		t.Errorf("the arrows ask for %q", got)
	}
	if key(0, ui.KeyEnter); a.took() != "select 节点选择 Tokyo 065" {
		t.Error("Enter does not choose")
	}

	// And from the search field.
	key(ui.Cmd, ui.KeyF)
	if f, _ := trayFocused(tt); f.Name != "搜索节点" {
		t.Fatalf("⌘F leads to %q", f.Name)
	}
	if key(0, ui.KeyEnter); a.took() != "" {
		t.Error("Enter chooses before the keys are at a row")
	}
	high := trayListAt(t, tt).H
	tt.Type("7")
	tt.Frame()
	if key(0, ui.KeyDown); p.keyAt != "Tokyo 070" {
		t.Errorf("the first arrow leads to %q", p.keyAt)
	}
	key(0, ui.KeyDown)
	at("Tokyo 071")
	if key(0, ui.KeyEnter); a.took() != "select 节点选择 Tokyo 071" {
		t.Error("Enter does not choose what was found")
	}
	tt.Type("9")
	tt.Frame()
	if win.fit(t); trayListAt(t, tt).H != high || p.keyed {
		t.Errorf("with fewer nodes the list is %.0f high, and was %.0f; keys %v", trayListAt(t, tt).H, high, p.keyed)
	}

	// Escape, from the last thing opened back to the window itself.
	key(0, ui.KeyEscape)
	if p.searching || p.query != "" {
		t.Errorf("Escape leaves the search open, with %q", p.query)
	}
	if f, _ := trayFocused(tt); f.Name != "搜索" {
		t.Errorf("after the search the focus is at %q", f.Name)
	}
	tt.Frame()
	trayRowAt(t, tt, "Tokyo 070") // it is back at the node in use

	trayClick(t, tt, "切换代理组，当前 节点选择")
	key(ui.Cmd, ui.KeyF)
	if f, _ := trayFocused(tt); f.Name != "搜索代理组" {
		t.Errorf("⌘F over the groups leads to %q", f.Name)
	}
	trayTap(t, tt, "TUN 模式")
	open := func() string { return fmt.Sprint(p.tunAsk != nil, p.searching, p.groupView) }
	for _, want := range []string{"false true true", "false false true", "false false false"} {
		if key(0, ui.KeyEscape); open() != want {
			t.Errorf("after Escape: %s, want %s", open(), want)
		}
	}

	// Without a list there is nothing to search.
	a.proxies = func(px *model.ProxySnapshot) { px.Groups = nil }
	tt.Frame()
	if key(ui.Cmd, ui.KeyF); p.searching {
		t.Error("⌘F searches where there is no group")
	}
	a.edit = func(st *model.Status) { st.Core = model.CoreStopped }
	tt.Frame()
	if key(ui.Cmd, ui.KeyF); p.searching {
		t.Error("⌘F searches while the core is stopped")
	}
}

// TestTrayPanelSearchEnds: a group that was found and chosen shows its nodes,
// all of them, and a core that stops ends a search.
func TestTrayPanelSearchEnds(t *testing.T) {
	a, p, tt, _ := newTrayCalls(t, nil)
	p.showGroups(true)
	p.openSearch()
	tt.Frame()
	tt.Type("香港 01") // the node 自动选择 leads to
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.group != "自动选择" || p.searching || p.query != "" || p.groupView {
		t.Errorf("the list is of %q, searching %v for %q, groups %v", p.group, p.searching, p.query, p.groupView)
	}
	p.openSearch()
	tt.Frame()
	a.edit = func(st *model.Status) { st.Core = model.CoreStopped }
	tt.Frame()
	a.edit = nil
	tt.Frame()
	if p.searching {
		t.Error("the search is still open")
	}
}

// TestTrayPanelNodeTitle: the room the name of the node is given is what it has
// beside the switch, and its line is as high at any size: 30, or what the font
// takes for the largest.
func TestTrayPanelNodeTitle(t *testing.T) {
	for _, names := range [][]string{
		{"HK", "Tokyo Premium IEPL 03", "Tokyo Premium IEPL Streaming Unlimited Devices 03"},
		{"香港", "香港高级专线流媒体 03", "香港高级专线流媒体解锁不限设备数量超长名称 03"},
	} {
		trayTitles(t, names)
	}
}

// trayTitles is for names in one script: the last does not fit at any size.
func trayTitles(t *testing.T, names []string) {
	t.Helper()
	line := max(30, linesHeight(t, names[0], 24, 1000))
	var widths []float32
	for _, name := range names {
		_, _, tt, _ := newTrayCalls(t, func(_ *testing.T, a *trayAPI) {
			a.proxies = func(px *model.ProxySnapshot) {
				px.Groups[0].All, px.Groups[0].Now = []string{name}, name
				px.Proxies[name] = model.Proxy{Name: name, Delay: 42}
			}
		})
		b, sw := trayRowAt(t, tt, "当前节点，"+name).Bounds, traySwitch(t, tt, "内核开关").Bounds
		if b.X+b.W > sw.X-11 || max(b.H-line, line-b.H) > 0.1 {
			t.Errorf("%q is at %+v, the switch at %+v, a line %.1f high", name, b, sw, line)
		}
		widths = append(widths, b.W)
	}
	if room := widths[2]; room < trayNameRoom-20 || room > trayNameRoom+0.5 {
		t.Errorf("a name too long is %.0f wide, there is room for %d", room, trayNameRoom)
	}
}

// TestTrayPanelLargeRows: larger text has higher rows, and the subscription's
// name stays on one line.
func TestTrayPanelLargeRows(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		sh := trayState("running")
		sh.pref = ui.Preferences{TextScale: scale}
		tt := sh.open(t, false)
		row := trayRowAt(t, tt, "东京 03").Bounds
		menu, ok := tt.Access("切换订阅")
		if !ok {
			t.Fatal("no subscription")
		}
		if size := 13 * scale; row.H < max(33.9, size*1.5+7.9) {
			t.Errorf("at %v a row is %.0f high", scale, row.H)
		}
		if menu.Bounds.H > 24*scale+8 {
			t.Errorf("at %v the name of the subscription is %.0f high", scale, menu.Bounds.H)
		}
	}
}

// TestTrayPanelSearchComposes: Escape gives up what an input method composes,
// not the search.
func TestTrayPanelSearchComposes(t *testing.T) {
	_, p, tt, _ := newTrayCalls(t, nil)
	p.openSearch()
	tt.Frame()
	tt.Compose("xiang", 5)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !p.searching {
		t.Error("the search is closed")
	}
}

// TestTrayPanelChainNode: the last hop of a chain goes by the name of its node.
func TestTrayPanelChainNode(t *testing.T) {
	hop := profile.ChainCloneName("c1", 2)
	from := trayGroups{
		ProxySnapshot: model.ProxySnapshot{Proxies: map[string]model.Proxy{hop: {Name: hop, Delay: 90}}},
		byName:        map[string]model.ProxyGroup{"Relay": {Name: "Relay", Type: model.GroupSelect, Now: hop, All: []string{hop}}},
		chains:        []model.ProxyChain{{ID: "c1", Hops: []string{"HK", "JP"}}},
	}
	main := model.ProxyGroup{Name: "Main", Type: model.GroupSelect, Now: "Relay", All: []string{"Relay", hop}}
	rows := nodeRows(main, from, "")
	if len(rows) != 1 || rows[0].via != "JP" || rows[0].test != hop || rows[0].delay != 90 || !rows[0].cur {
		t.Errorf("%+v", rows)
	}
	if got := groupRows([]model.ProxyGroup{from.byName["Relay"]}, "", from, "jp"); len(got) != 1 {
		t.Errorf("the group is not found by its node: %+v", got)
	}
}

// TestTrayPanelRowPointed: a row under the pointer is lit, has the pin a click
// would set, and tells what the node is.
func TestTrayPanelRowPointed(t *testing.T) {
	_, p, tt, _ := newTrayCalls(t, nil)
	p.selectGroup("自动选择")
	tt.Frame()
	tt.Frame()
	b := trayRowAt(t, tt, "香港 02").Bounds
	inks := func() (pin, lit int) {
		ground := env.TokensFor(false, false).Card
		for x := int(b.X) + 8; x < int(b.X)+22; x++ {
			for y := int(b.Y) + 8; y < int(b.Y)+26; y++ {
				if px := tt.Image().RGBAAt(x, y); abs(int(px.R)-int(ground.R)) > 60 {
					pin++
				}
			}
		}
		if !isColor(tt, int(b.X+b.W/2), int(b.Y)+4, ground) {
			lit = 1
		}
		return pin, lit
	}
	if pin, lit := inks(); pin != 0 || lit != 0 {
		t.Errorf("before: %d, %d", pin, lit)
	}
	tt.Move(b.X+b.W/2, b.Y+b.H/2)
	pass(tt, 2*time.Second)
	if pin, lit := inks(); pin < 5 || lit != 1 {
		t.Errorf("under the pointer: %d pixels of a pin, lit %d", pin, lit)
	}
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "香港 02\n") }) {
		t.Errorf("no tip: %q", tt.Texts())
	}
}

// TestTrayPanelRowsFollow: a card that is no longer as high as fits is laid out
// again, though nothing else asks for a frame, as a list of its own does.
func TestTrayPanelRowsFollow(t *testing.T) {
	_, p, tt, _ := newTrayCalls(t, nil)
	p.openSearch()
	tt.Frame()
	tt.Type("zz")
	tt.Frame()
	foot := func() float32 { return trayRowAt(t, tt, "打开 Lanflow").Bounds.Y }
	want := foot()
	p.rowsRoom = 100 // as if there had been this much
	tt.Frame()       // and the frames it asks for
	if got := foot(); got != want || tt.FramePending() {
		t.Errorf("the footer is at %.0f, not at %.0f; a frame asked for: %v", got, want, tt.FramePending())
	}
}

// TestTrayPanelDirect: in Direct the card says that a node has no effect yet,
// which can be chosen all the same.
func TestTrayPanelDirect(t *testing.T) {
	a, _, tt, _ := newTrayCalls(t, nil)
	const says = "直连时不生效"
	if tt.HasText(says) {
		t.Errorf("it says so in %q", tt.Texts())
	}
	a.edit = func(st *model.Status) { st.Mode = model.ModeDirect }
	tt.Frame()
	if !tt.HasText(says) {
		t.Errorf("it does not say so: %q", tt.Texts())
	}
	if trayPick(t, tt, "香港 02"); a.took() != "select 节点选择 香港 02" {
		t.Error("no node can be chosen")
	}
}

// traySlow is trayCalls whose choices take until gate is closed.
type traySlow struct {
	*trayCalls
	gate chan struct{}
	fail bool
}

func (a *traySlow) SelectProxy(group, node string) error {
	<-a.gate
	if a.fail {
		return errors.New("no")
	}
	return a.trayAPI.SelectProxy(group, node)
}

// TestTrayPanelNodeAtOnce: the head goes to the node that was clicked as its
// row does, before the core answers, and back with it.
func TestTrayPanelNodeAtOnce(t *testing.T) {
	for _, fail := range []bool{false, true} {
		a := &traySlow{&trayCalls{trayAPI: newTrayAPI(t)}, make(chan struct{}), fail}
		h, p, tt := newTrayPanelTester(t, a, true)
		done := make(chan struct{})
		h.async, p.redraw = true, func() { close(done) }
		tt.Frame()
		is := func(when, name, delay string) {
			t.Helper()
			tt.Frame()
			for _, row := range []string{"香港 02", "东京 03"} {
				if on := strings.HasPrefix(trayRowAt(t, tt, row).Value, "已选中"); on != (row == name) {
					t.Errorf("fail %v, %s: %s is checked: %v", fail, when, row, on)
				}
			}
			if head := trayRowAt(t, tt, "当前节点，"+name); head.Value != delay {
				t.Errorf("fail %v, %s: the head reads %q", fail, when, head.Value)
			}
		}
		b := trayRowAt(t, tt, "香港 02").Bounds
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		is("at once", "香港 02", "238 毫秒")
		close(a.gate)
		<-done
		if fail {
			is("after it failed", "东京 03", "86 毫秒")
		} else {
			is("after it", "香港 02", "238 毫秒")
		}
	}
}

// trayAll has the first group hold the nodes named with place, now in use.
func trayAll(place string, n, now int) func(px *model.ProxySnapshot) {
	return func(px *model.ProxySnapshot) {
		all := make([]string, n)
		for i := range all {
			all[i] = fmt.Sprintf("%s %03d", place, i)
			px.Proxies[all[i]] = model.Proxy{Name: all[i], Delay: 42}
		}
		px.Groups[0].All, px.Groups[0].Now = all, all[now]
	}
}

// trayTop is the first row that shows in the list.
func trayTop(t *testing.T, tt *ui.Tester) string {
	t.Helper()
	list := trayListAt(t, tt)
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleListItem && a.Bounds.H > 0 && a.Bounds.Y+a.Bounds.H/2 > list.Y {
			return a.Name
		}
	}
	return ""
}

// trayFollow is a panel over the nodes of trayAll, 70 in use, with what its
// list is at.
type trayFollow struct {
	*trayCalls
	t    *testing.T
	p    *trayPanel
	tt   *ui.Tester
	win  *trayWindow
	core model.CoreState
	sub  string
}

func newTrayFollow(t *testing.T, core model.CoreState) *trayFollow {
	t.Helper()
	f := &trayFollow{trayCalls: &trayCalls{trayAPI: newTrayAPI(t)}, t: t, core: core, sub: "a"}
	f.edit = func(st *model.Status) { st.Core, st.CurrentSubscription = f.core, f.sub }
	f.proxies = trayAll("Tokyo", 300, 70)
	_, f.p, f.tt = newTrayPanelTester(t, f, true)
	f.win = trayFlyout(f.tt)
	f.win.fit(t)
	return f
}

// is has the panel go on for d and checks which row is first then.
func (f *trayFollow) is(when string, d time.Duration, want string) {
	f.t.Helper()
	f.tt.Frame()
	f.win.run(d, nil)
	if got := trayTop(f.t, f.tt); got != want {
		f.t.Errorf("%s the list is at %q, want %q", when, got, want)
	}
}

// wheel is the user scrolling the list to row i.
func (f *trayFollow) wheel(i int) {
	f.t.Helper()
	f.p.nodeList.ScrollTo(i-1, ui.Start)
	f.tt.Frame()
	b := trayListAt(f.t, f.tt)
	f.tt.Wheel(b.X+50, b.Y+50, 0, 34)
	f.win.run(300*time.Millisecond, nil)
}

// TestTrayPanelFollows: the list goes to the node in use as the nodes of
// another subscription come, which is after it is chosen, and again as the one
// chosen last is in use, not the first.
func TestTrayPanelFollows(t *testing.T) {
	const soon = 100 * time.Millisecond
	f := newTrayFollow(t, model.CoreRunning)
	f.is("with the first", soon, "Tokyo 068")
	f.wheel(10)
	f.is("scrolled", soon, "Tokyo 010")
	f.proxies = trayAll("Tokyo", 300, 90)
	f.is("with another node in use", soon, "Tokyo 010")
	old := f.proxies
	f.proxies = func(px *model.ProxySnapshot) {
		old(px)
		px.Groups[0].All = append([]string{"DIRECT", "REJECT"}, px.Groups[0].All...)
	}
	f.is("with more above", soon, "Tokyo 010")

	f.sub = "b"
	f.is("while the core has the nodes of the one before", 2*time.Second, "Tokyo 010")
	f.proxies = trayAll("Osaka", 300, 0)
	f.is("with the first node of the next in use", 2*time.Second, "Osaka 000")
	f.proxies = trayAll("Osaka", 300, 200)
	f.is("with the one chosen last", 2*time.Second, "Osaka 198")
	f.proxies = trayAll("Osaka", 300, 210)
	f.is("and yet another", trayFollowFor, "Osaka 208")
	f.proxies = trayAll("Osaka", 300, 100)
	f.is("long after", soon, "Osaka 208")

	f.sub, f.proxies = "c", trayAll("Osaka", 300, 150) // the same but for the node in use
	f.is("with the nodes at once", trayFollowFor, "Osaka 148")
	f.sub = "d" // the same altogether
	f.is("with the same nodes", trayFollowFor, "Osaka 148")
	f.proxies = trayAll("Osaka", 300, 160)
	f.is("long after those", soon, "Osaka 148")
	f.sub, f.proxies = "e", func(px *model.ProxySnapshot) { // the same one, not where it was
		trayAll("Osaka", 300, 160)(px)
		all := slices.DeleteFunc(px.Groups[0].All, func(n string) bool { return n == "Osaka 160" })
		px.Groups[0].All = append(all, "Osaka 160")
	}
	f.is("with the same node at the end", trayFollowFor, "Osaka 295")

	// Another group is another list, whoever chose.
	f.wheel(20)
	next := trayAll("Kyoto", 300, 250)
	f.proxies = func(px *model.ProxySnapshot) {
		next(px)
		px.Groups[0].Name, px.MainGroup = "Other", "Other"
	}
	f.is("with the group gone", soon, "Kyoto 248")
}

// TestTrayPanelFollowsStart: so it does as the core starts, with the nodes from
// before it stopped for some frames, or none.
func TestTrayPanelFollowsStart(t *testing.T) {
	for _, open := range []bool{false, true} { // while it ran before
		for frames := range 4 {
			f := newTrayFollow(t, model.CoreStopped)
			if open {
				f.core = model.CoreRunning
				f.is("before", trayFollowFor+time.Second, "Tokyo 068")
				f.wheel(10)
			}
			f.core, f.sub = model.CoreStopped, "b"
			f.tt.Frame()
			pass(f.tt, time.Minute)
			f.core = model.CoreRunning
			for range frames {
				f.tt.Frame()
			}
			f.proxies = trayAll("Osaka", 300, 0)
			f.tt.Frame()
			f.proxies = trayAll("Osaka", 300, 200)
			f.is(fmt.Sprintf("open before %v, %d frames with the old nodes:", open, frames), time.Second, "Osaka 198")
		}
	}
}

// TestTrayPanelFollowEnds: whatever the user does with the list ends that at
// once; with the list of the groups it goes on, and leaves that where it is.
func TestTrayPanelFollowEnds(t *testing.T) {
	toList := func(f *trayFollow) {
		for i := 0; i < 20 && !f.p.keysIn; i++ {
			f.tt.Key(0, ui.KeyTab)
		}
	}
	for _, tc := range []struct {
		name string
		do   func(f *trayFollow)
		on   bool
	}{
		{"nothing", func(f *trayFollow) {}, true},
		{"tab", toList, true},
		{"wheel", func(f *trayFollow) { f.wheel(80) }, false},
		{"space", func(f *trayFollow) { toList(f); f.tt.Key(0, ui.KeySpace) }, false},
		{"key", func(f *trayFollow) { toList(f); f.tt.Key(0, ui.KeyDown) }, false},
		{"fix", func(f *trayFollow) { trayPick(f.t, f.tt, "Tokyo 069") }, false},
		{"unfix", func(f *trayFollow) { trayPick(f.t, f.tt, "Tokyo 070") }, false},
		{"enter", func(f *trayFollow) { toList(f); f.tt.Key(0, ui.KeyEnter) }, false},
		{"search", func(f *trayFollow) { f.tt.Key(ui.Cmd, ui.KeyF); f.tt.Type("Tokyo 1") }, false},
		{"groups", func(f *trayFollow) {
			f.p.showGroups(true)
			f.tt.Frame()
			toList(f)
			f.tt.Key(0, ui.KeyDown)
			f.p.selectGroup("节点选择")
		}, true},
	} {
		f, now, fixed := newTrayFollow(t, model.CoreRunning), 70, "Tokyo 070"
		f.proxies = func(px *model.ProxySnapshot) {
			trayAll("Tokyo", 300, now)(px)
			px.Groups[0].Type, px.Groups[0].Fixed = model.GroupURLTest, fixed
		}
		f.is(tc.name, 100*time.Millisecond, "Tokyo 068")
		f.p.locate = true // with 自动 over the nodes now
		f.is(tc.name, 100*time.Millisecond, "Tokyo 068")
		f.sub = "b"
		f.tt.Frame()
		tc.do(f)
		f.tt.Frame()
		f.win.run(300*time.Millisecond, nil)
		if f.p.following != tc.on {
			t.Errorf("%s: following %v", tc.name, f.p.following)
		}
		want := trayTop(t, f.tt)
		if tc.on {
			want = "Tokyo 198"
		}
		now, fixed = 200, "Tokyo 200"
		f.is(tc.name+":", 300*time.Millisecond, want)
	}
}

// TestTrayPanelFollowGroups: the list of the groups is not of the nodes: it stays.
func TestTrayPanelFollowGroups(t *testing.T) {
	f, now := newTrayFollow(t, model.CoreRunning), 70
	f.proxies = func(px *model.ProxySnapshot) {
		trayAll("Tokyo", 300, now)(px)
		for i := range 20 {
			g := px.Groups[0]
			g.Name = fmt.Sprintf("Group %02d", i)
			px.Groups = append(px.Groups, g)
		}
	}
	f.p.showGroups(true)
	f.is("at first", time.Second, "节点选择")
	f.p.groupList.ScrollTo(10, ui.Start)
	f.tt.Frame()
	top := trayTop(t, f.tt)
	f.sub = "b"
	f.tt.Frame()
	now = 200
	f.is("with the nodes of the next", time.Second, top)
	f.p.showGroups(false)
	f.is("back", time.Second, "Tokyo 198")
}

// TestTrayPanelFollowRests: nothing is drawn while the nodes are awaited, but
// once as that is over.
func TestTrayPanelFollowRests(t *testing.T) {
	f := newTrayFollow(t, model.CoreRunning)
	f.is("at first", time.Second, "Tokyo 068")
	f.sub = "b"
	f.tt.Frame()
	if !f.p.following || f.p.locate {
		t.Fatalf("following %v, locate %v", f.p.following, f.p.locate)
	}
	pass(f.tt, time.Second)
	asked, edit := 0, f.edit // in each frame
	f.edit = func(st *model.Status) { asked++; edit(st) }
	if pass(f.tt, trayFollowFor-1500*time.Millisecond); asked > 0 || !f.p.following {
		t.Errorf("while it waits: drawn, asked %d times, following %v", asked, f.p.following)
	}
	if pass(f.tt, time.Second); asked == 0 || f.p.following {
		t.Errorf("after it: asked %d times, following %v", asked, f.p.following)
	}
	asked = 0
	if pass(f.tt, time.Minute); asked > 0 {
		t.Errorf("long after: drawn, asked %d times", asked)
	}
}

// TestTrayPanelFocusAfterGroup: a group found and chosen leaves the focus in the
// list of its nodes, not nowhere.
func TestTrayPanelFocusAfterGroup(t *testing.T) {
	for _, keys := range []bool{false, true} {
		_, p, tt, _ := newTrayCalls(t, nil)
		p.showGroups(true)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("自动")
		tt.Frame()
		if keys {
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnter)
		} else {
			trayPick(t, tt, "自动选择")
		}
		tt.Frame()
		if f, ok := trayFocused(tt); !ok || f.Role != ui.RoleList || p.group != "自动选择" {
			t.Errorf("by the keys %v: the focus is at %q, the group is %q", keys, f.Name, p.group)
		}
	}
}

// TestTrayPanelKeysInSight: the row of the keys shows wherever they go, and
// Enter chooses none that does not.
func TestTrayPanelKeysInSight(t *testing.T) {
	a, p, tt, win := newTrayCalls(t, func(t *testing.T, a *trayAPI) { trayNodes(a, 300) })
	key := func(k ui.Key, want string) {
		t.Helper()
		tt.Key(0, k)
		win.run(200*time.Millisecond, nil)
		list, row := trayListAt(t, tt), trayRowAt(t, tt, want).Bounds
		if p.keyAt != want || row.Y < list.Y-0.6 || row.Y+row.H > list.Y+list.H+0.6 {
			t.Errorf("after %v the keys are at %q, %q is at %+v in %+v", k, p.keyAt, want, row, list)
		}
	}
	p.nodeList.ScrollTo(299, ui.End)
	for range 8 {
		tt.Key(0, ui.KeyTab)
	}
	key(ui.KeyTab, "Tokyo 070")
	key(ui.KeyPageDown, "Tokyo 075")
	key(ui.KeyPageDown, "Tokyo 080")
	key(ui.KeyPageUp, "Tokyo 075")
	key(ui.KeyEnd, "Tokyo 299")
	key(ui.KeyDown, "Tokyo 299")
	key(ui.KeyHome, "Tokyo 000")
	key(ui.KeyDown, "Tokyo 001")

	list := trayListAt(t, tt)
	for _, away := range []func(){
		func() { tt.Wheel(list.X+50, list.Y+50, 0, 3000) },
		func() { tt.Key(0, ui.KeySpace); tt.Key(0, ui.KeySpace) },
	} {
		away()
		win.run(200*time.Millisecond, nil)
		if top := trayTop(t, tt); top == "Tokyo 000" {
			t.Fatal("the list is not scrolled")
		}
		if key(ui.KeyEnter, "Tokyo 001"); a.took() != "" {
			t.Error("Enter chooses a node that is out of sight")
		}
		if key(ui.KeyEnter, "Tokyo 001"); a.took() != "select 节点选择 Tokyo 001" {
			t.Error("Enter does not choose it once it shows")
		}
	}

	// Its node is gone: the one in its place is next, not the one in use.
	key(ui.KeyEnd, "Tokyo 299")
	key(ui.KeyPageUp, "Tokyo 294")
	many := a.proxies
	a.proxies = func(px *model.ProxySnapshot) {
		many(px)
		px.Groups[0].All = slices.DeleteFunc(px.Groups[0].All, func(n string) bool { return n == "Tokyo 294" })
	}
	tt.Frame()
	if key(ui.KeyEnter, "Tokyo 295"); a.took() != "select 节点选择 Tokyo 295" {
		t.Error("Enter does not choose the node in the place of the one gone")
	}

	// The list stays in sight with larger text, wherever what is over it is
	// scrolled to.
	tt.SetPreferences(ui.Preferences{TextScale: 2})
	trayTap(t, tt, "TUN 模式")
	p.focusList = true
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	at := p.keyAt
	for _, to := range []float32{-3000, 3000} {
		win.run(500*time.Millisecond, nil)
		tt.Wheel(170, 30, 0, to)
		win.run(500*time.Millisecond, nil)
		if row := trayRowAt(t, tt, at).Bounds; row.H < p.rowH-0.1 {
			t.Errorf("the row of the keys is at %+v", row)
		}
		if tt.Key(0, ui.KeyEnter); a.took() != "select 节点选择 "+at {
			t.Error("Enter does not choose it")
		}
	}
}

// TestTrayPanelEscapeOverSearch: Escape closes the question about TUN first,
// though the focus is in the field, and what was typed stays.
func TestTrayPanelEscapeOverSearch(t *testing.T) {
	_, p, tt, _ := newTrayCalls(t, nil)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("香")
	trayTap(t, tt, "TUN 模式")
	f, _ := tt.Access("搜索节点")
	tt.ClickAt(f.Bounds.X+60, f.Bounds.Y+f.Bounds.H/2)
	tt.Key(0, ui.KeyDown)
	at := p.keyAt
	for i, want := range []string{"false true 香", "false false "} {
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if got := fmt.Sprint(p.tunAsk != nil, p.searching, " "+p.query); strings.ReplaceAll(got, "  ", " ") != want {
			t.Errorf("after Escape %d: %q, want %q", i+1, got, want)
		}
		if i > 0 {
			break
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "东京 03"); ok || !p.keyed || p.keyAt != at {
			t.Errorf("the list is not as it was: keys at %q, %q", p.keyAt, tt.Texts())
		}
		tt.ClickAt(f.Bounds.X+60, trayFieldY(t, tt))
		tt.Type("港")
		tt.Frame()
		if p.query != "香港" {
			t.Errorf("typing goes on with %q", p.query)
		}
		tt.Key(0, ui.KeyBackspace)
	}
}

func trayFieldY(t *testing.T, tt *ui.Tester) float32 {
	t.Helper()
	f, ok := tt.Access("搜索节点")
	if !ok {
		t.Fatal("no field")
	}
	return f.Bounds.Y + f.Bounds.H/2
}

// TestTrayPanelRowIsWhole: a click anywhere on a row chooses its node or tests
// it, as the ground under the pointer says.
func TestTrayPanelRowIsWhole(t *testing.T) {
	a, p, tt, _ := newTrayCalls(t, nil)
	try := func(name, choose, test string) {
		t.Helper()
		row, list, seen := trayRowAt(t, tt, name).Bounds, trayListAt(t, tt), map[string]bool{}
		click := func(x, y float32) {
			t.Helper()
			tt.ClickAt(x, y)
			got := a.took()
			if seen[got] = true; got != choose && (test == "" || got != test || x < row.X+row.W) {
				t.Fatalf("%s: a click at %.1f, %.1f of %+v asks for %q", name, x-list.X, y-row.Y, row, got)
			}
		}
		for x := list.X + 0.5; x < list.X+list.W; x += 5 {
			click(x, row.Y+1)
			click(x, row.Y+row.H/2)
		}
		for y := row.Y + 0.5; y < row.Y+row.H; y++ {
			for _, x := range []float32{list.X + 1, row.X + row.W - 1, row.X + row.W + 1, list.X + list.W - 30, list.X + list.W - 1} {
				click(min(x, list.X+list.W-1), y)
			}
		}
		if !seen[choose] || test != "" && !seen[test] {
			t.Errorf("%s: only %v", name, seen)
		}
	}
	try("香港 02", "select 节点选择 香港 02", "test 香港 02")
	a.proxies = func(px *model.ProxySnapshot) { px.Groups[1].Fixed, px.Groups[1].Now = "香港 02", "香港 02" }
	p.selectGroup("自动选择")
	tt.Frame()
	try("自动", "unfix 自动选择", "")
}

// TestTrayPanelLongNameLarge: with larger text a long name has two lines at most,
// as close as their size asks and the font lets them, and two whole rows of the
// list show under it.
func TestTrayPanelLongNameLarge(t *testing.T) {
	const long = "🇯🇵 日本 Tokyo IEPL 专线 Premium Unlimited Streaming 流媒体解锁 03"
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, tc := range []struct {
		lang  string
		scale float32
	}{{i18n.ZH, 1}, {i18n.ZH, 1.1}, {i18n.ZH, 1.5}, {i18n.ZH, 2}, {i18n.JA, 1.5}, {i18n.EN, 2}, {i18n.KO, 2}} {
		scale := tc.scale
		i18n.SetLang(tc.lang)
		sh := trayState("running")
		sh.pref = ui.Preferences{TextScale: scale}
		sh.set = func(_ *testing.T, a *trayAPI) {
			a.proxies = func(px *model.ProxySnapshot) {
				px.Groups[0].All = append([]string{long}, px.Groups[0].All...)
				px.Groups[0].Now, px.Proxies[long] = long, model.Proxy{Name: long, Delay: 79}
			}
		}
		tt := sh.open(t, false)
		head := trayRowAt(t, tt, i18n.Tf("当前节点，%s", long)).Bounds
		// The lines of a font can be higher than asked: those of Noto Sans CJK
		// are 1.45 of its size.
		least, most := float32(30), max(30, linesHeight(t, long, 24, 5000))
		if scale > 1 {
			size := 17 * scale
			least = 2 * size * trayNameLine
			most = max(least, 2*linesHeight(t, long, size, 5000))
		}
		if head.H < least-1 || head.H > most+1 {
			t.Errorf("%s at %v: the name is %.1f high, want %.1f to %.1f", tc.lang, scale, head.H, least, most)
		}
		list, foot, whole := trayListAt(t, tt), trayRowAt(t, tt, i18n.T("打开 Lanflow")).Bounds, 0
		for _, a := range tt.AccessAll() {
			if b := a.Bounds; a.Role == ui.RoleListItem && b.H > 33 && b.H >= 13*scale*1.5 && b.Y >= list.Y-0.6 && b.Y+b.H <= min(list.Y+list.H, foot.Y)+0.6 {
				whole++
			}
		}
		if whole < 2 {
			t.Errorf("%s at %v: %d rows show, in %+v over %+v", tc.lang, scale, whole, list, foot)
		}
	}
}

// TestTrayPanelKeepsRow: as the list has room for less, the node in use, or the
// row of the keys, stays in sight if it was, and the list where it is if not.
func TestTrayPanelKeepsRow(t *testing.T) {
	for _, what := range []string{"tun", "request", "both"} {
		for _, now := range []int{0, 70, 98, 99} {
			for _, by := range []string{"", "keys", "scrolled"} {
				if by == "keys" && what != "request" {
					continue // the click takes the keys with it
				}
				a := &trayCalls{trayAPI: newTrayAPI(t)}
				trayDecrypts(t, a.trayAPI)
				old := a.proxies
				a.proxies = func(px *model.ProxySnapshot) {
					if old != nil {
						old(px)
					}
					trayAll("Tokyo", 100, now)(px)
				}
				h, p, tt := newTrayPanelTester(t, a, true)
				win := trayFlyout(tt)
				win.run(time.Second, nil)
				want := fmt.Sprintf("Tokyo %03d", now)
				switch by {
				case "keys":
					for range 10 {
						tt.Key(0, ui.KeyTab)
						if p.keysIn {
							break
						}
					}
					key, to := ui.KeyPageDown, now+5 // the node in use may be out of sight then
					if now > 90 {
						key, to = ui.KeyPageUp, now-5
					}
					tt.Key(0, key)
					want = fmt.Sprintf("Tokyo %03d", to)
				case "scrolled":
					p.nodeList.ScrollTo(40, ui.Start)
					want = "Tokyo 040"
				}
				tt.Frame()
				before := trayListAt(t, tt).H
				if what != "tun" {
					trayRequests(h, 2)
					tt.Frame()
				}
				if what != "request" {
					trayTap(t, tt, "TUN 模式")
				}
				win.run(time.Second, nil)
				list, row := trayListAt(t, tt), trayRowAt(t, tt, want).Bounds
				if list.H >= before {
					t.Fatalf("%s: the list is as high", what)
				}
				if row.H < 33.9 || row.Y < list.Y-1 || row.Y+row.H > list.Y+list.H+1 {
					t.Errorf("%s, %d in use, %q: %q is at %+v in %+v", what, now, by, want, row, list)
				}
				if by == "scrolled" && trayTop(t, tt) != want {
					t.Errorf("%s: the list went to %q", what, trayTop(t, tt))
				}
			}
		}
	}
}

// TestTrayPanelDirectNote: it is on one line, whole, whatever the group's name;
// that is cut instead.
func TestTrayPanelDirectNote(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		for _, scale := range []float32{1, 1.1, 1.4, 1.5, 2} {
			for _, name := range []string{"Proxy", "🚀 手动切换节点", "Overseas Traffic Manual Select"} {
				sh := traySnap{pref: ui.Preferences{TextScale: scale}, set: func(t *testing.T, a *trayAPI) {
					trayDirect(t, a)
					a.proxies = func(px *model.ProxySnapshot) { px.Groups[0].Name, px.MainGroup = name, name }
				}}
				tt := sh.open(t, false)
				test, _ := tt.AccessByRole(ui.RoleButton, i18n.T("测试延迟"))
				ok := false
				for _, e := range layoutOf(tt) {
					if e.text == i18n.T("直连时不生效") {
						ok = !e.cut && e.box.H < 12*scale*2 && (scale >= trayLarge || e.box.X+e.box.W <= test.Bounds.X) && e.box.X+e.box.W <= trayPanelWidth-trayPanelPad
					}
				}
				if !ok || test.Bounds.X+test.Bounds.W > trayPanelWidth-trayPanelPad-32 {
					t.Errorf("%s at %v, %q: the note is cut or in the way", lang, scale, name)
				}
			}
		}
	}
}

// TestTrayPanelLowScreen: on a screen that is not high enough for the panel the
// list gives up whole rows, too, and the footer shows.
func TestTrayPanelLowScreen(t *testing.T) {
	for _, tc := range []struct{ work, want int }{{0, 600}, {492, 492}, {1040, 600}} {
		if got := trayMaxH(mygo.Rectangle{Height: tc.work}); got != tc.want {
			t.Errorf("on %d the panel is at most %d high", tc.work, got)
		}
	}
	for _, name := range []string{"running", "agent-request", "tun-install"} {
		sh := trayState(name)
		sh.os = "windows"
		prep := sh.prep
		sh.prep = func(t *testing.T, h *panelTestHost, p *trayPanel, tt *ui.Tester) {
			p.maxH = 492
			tt.Frame()
			if prep != nil {
				prep(t, h, p, tt)
			}
		}
		tt := sh.open(t, false)
		list, foot := trayListAt(t, tt), trayRowAt(t, tt, "打开 Lanflow").Bounds
		n := float32(int(list.H/34 + 0.5))
		if d := list.H - n*34; max(d, -d) > 0.1 || n < 2 || n > 5 || list.Y+list.H > foot.Y || foot.Y+foot.H > 492 || trayPanelH(t, tt) > 492 {
			t.Errorf("%s: the list is at %+v, the footer at %+v", name, list, foot)
		}
	}
}
