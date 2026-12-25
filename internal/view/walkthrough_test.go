package view

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/subs"
)

// What a walk through the pages in the simulators found (T38).

// systemText is a page in a window whose theme has a system's own size of
// text. MyGo's themes have that of the system the tests run on, a Mac's 13,
// which is a tablet's TextCaption too: what forgets to set a size shows only
// with 17 of iOS and 16 of Android.
type systemText struct {
	pageView
	size float32
}

func (p systemText) View(c *ui.Context) {
	t := *c.Theme()
	t.FontSize = p.size
	c.SetTheme(&t)
	p.pageView.View(c)
}

// TestTableTitlesAreCaptions: the titles of all tables have the size of a
// caption, on a computer and in the looks of an iPad and an Android tablet,
// whatever size the system's text has.
func TestTableTitlesAreCaptions(t *testing.T) {
	// system is the size of the system's text, 0 for the one it runs on.
	check := func(t *testing.T, size, system float32, s *Shell, tt *ui.Tester) {
		for _, p := range []env.Page{env.Subs, env.Conns, env.Rules, env.Capture} {
			if p == env.Capture && !s.captureShown() {
				continue
			}
			if system > 0 {
				s.pages[p] = systemText{s.getPage(p), system}
			}
			s.navigate(p, "")
			tt.Frame()
			pass(tt, time.Second)
			heads := 0
			for _, e := range layoutOf(tt) {
				for o := e.outer; o != nil && e.text != ""; o = o.outer {
					if o.role != ui.RoleColumnHeader {
						continue
					}
					if heads++; e.size != size {
						t.Errorf("%s: the title %s is at %v, want %v", p, e.text, e.size, size)
					}
					break
				}
			}
			if heads < 4 {
				t.Errorf("%s: %d titles of columns", p, heads)
			}
		}
	}
	t.Run("desktop", func(t *testing.T) {
		_, s, tt := newTest(t)
		check(t, 12, 0, s, tt)
	})
	mobileLooks(t, func(t *testing.T) {
		system := float32(17)
		if strings.HasSuffix(t.Name(), "/android") {
			system = 16
		}
		_, s, tt := newTabletTest(t, 1180, 820)
		check(t, 13, system, s, tt)
	})
}

// TestTitlesDoNotJump: the title is at the same height on every page of a
// computer and a tablet, with controls beside it or not.
func TestTitlesDoNotJump(t *testing.T) {
	check := func(t *testing.T, s *Shell, tt *ui.Tester) {
		at, titles := map[float32][]string{}, 0
		// 聚合订阅, without one, has no controls.
		pages := []env.Page{env.Overview, env.Proxies, env.Subs, env.Aggregate, env.Conns, env.Capture, env.Rules, env.Stats, env.Logs, env.Settings, env.Net, env.Probe}
		for _, p := range pages {
			s.navigate(p, "")
			tt.Frame()
			pass(tt, time.Second)
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleHeading && a.Name == env.Title(p) {
					y := float32(math.Round(float64(a.Bounds.Y+a.Bounds.H/2)*2) / 2)
					at[y] = append(at[y], string(p))
					titles++
				}
			}
		}
		if t.Log(at); titles != len(pages) || len(at) != 1 {
			t.Errorf("the titles are at %v", at)
		}
	}
	t.Run("desktop", func(t *testing.T) {
		_, s, tt := newTest(t)
		check(t, s, tt)
	})
	t.Run("tablet", func(t *testing.T) {
		_, s, tt := newTabletTest(t, 1180, 820)
		check(t, s, tt)
	})
}

// TestTabletConnsNamesProcess: with a tablet on its side 进程 has room for
// 8 letters of a program's name.
func TestTabletConnsNamesProcess(t *testing.T) {
	var name float32
	ui.NewTester(envtest.Themed(env.FormTablet, func(c *ui.Context) {
		size, weight := env.TextStyle(c, env.TextBody)
		name, _ = c.MeasureText(0, ui.Span{Text: "Telegram", Size: size, Weight: weight})
	}), 400, 200)
	_, s, tt := newTabletTest(t, 1024, 820)
	s.navigate(env.Conns, "")
	// From the smallest iPad to the largest, and what is between them.
	for w := 1080; w <= 1376; w += 8 {
		resize(tt, w, 820)
		process, next := columnAt(tt, "进程"), columnAt(tt, "出口")
		if r := columnAt(tt, "规则"); r > process {
			next = r
		}
		if process == 0 || next == 0 {
			t.Fatalf("%d: no columns in %q", w, tt.Texts())
		}
		// The columns' padding, the tile and the space after it.
		if room := next - process - 20 - 28 - 8; room < name-0.5 {
			t.Errorf("%d wide: %v for a name, want %v", w, room, name)
		}
	}
}

// columnAt is where the title of a table's column begins, 0 for none.
func columnAt(tt *ui.Tester, title string) float32 {
	r, _ := tt.Find(title)
	return r.X
}

// TestTabletMenusAreNotDesktop: the menus on a tablet's pages speak of
// nothing only a computer has.
func TestTabletMenusAreNotDesktop(t *testing.T) {
	banned := []string{"资源管理器", "访达", "文件管理器", "托盘", "菜单栏", "右键", "Ctrl", "⌘", "快捷键"}
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newTabletSketch(t, 1180, 820)
		check := func(where string) {
			t.Helper()
			for _, txt := range tt.Texts() {
				if slices.ContainsFunc(banned, func(b string) bool { return strings.Contains(txt, b) }) {
					t.Errorf("%s: %q", where, txt)
				}
			}
		}
		for _, p := range []env.Page{env.Overview, env.Proxies, env.Subs, env.Conns, env.Rules, env.Stats, env.Logs, env.Settings, env.Net, env.Probe} {
			s.navigate(p, "")
			tt.Frame()
			pass(tt, time.Second)
			check(string(p))
			var menus []ui.Rect
			for _, a := range tt.AccessAll() {
				if strings.HasPrefix(a.Name, i18n.T("更多")) && a.Bounds.H > 0 && a.Bounds.Y < 800 {
					menus = append(menus, a.Bounds)
				}
			}
			for i, m := range menus[:min(len(menus), 3)] {
				tt.ClickAt(m.X+m.W/2, m.Y+m.H/2)
				tt.Frame()
				pass(tt, time.Second)
				check(fmt.Sprintf("%s, menu %d", p, i))
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				pass(tt, time.Second)
			}
			if p == env.Subs && len(menus) == 0 {
				t.Error("订阅 has no menus")
			}
		}
	})
}

// TestTabletNetworkCards: the title of a card of 网络 is as far from the
// card's top as from its side, and beside a button too, which has a finger's
// size.
func TestTabletNetworkCards(t *testing.T) {
	_, s, tt := newTabletTest(t, 1180, 820)
	s.navigate(env.Net, "")
	resize(tt, 1180, 2000)
	pass(tt, time.Second)
	im := tt.Image()
	for _, title := range []string{"直连出口", "本机网络", "代理状态"} {
		r, ok := tt.Find(i18n.T(title))
		if !ok {
			t.Fatalf("no %s", title)
		}
		// Up from the title, clear of the rounded corner, to the card's edge.
		x, y := int(r.X)+20, int(r.Y)-2
		card := im.RGBAAt(x, y)
		for y > 0 && im.RGBAAt(x, y) == card {
			y--
		}
		if above := r.Y - float32(y+1); above < 18 || above > 23 {
			t.Errorf("%s: %v above the title, 20 beside it", title, above)
		}
	}
	b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("重新获取公网地址"))
	if !ok || b.Bounds.H < env.TouchSize {
		t.Errorf("the button is %v high (%v)", b.Bounds.H, ok)
	}
}

// TestImportShowsRow: what was imported comes into view in a list longer than
// the window, on a computer, a tablet and a phone, and no notification says
// what the list does.
func TestImportShowsRow(t *testing.T) {
	for name, open := range map[string]func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester){
		"desktop":         newSketch,
		"tablet":          func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) },
		"tablet portrait": func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 744, 1133) },
		"phone":           newPhoneSketch,
	} {
		t.Run(name, func(t *testing.T) {
			api, s, tt := open(t)
			s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, nil)
			for i := range 20 {
				if _, err := api.ImportSubscriptionURL(fmt.Sprintf("https://many.example.com/%d", i), fmt.Sprintf("很多 %d", i), "", false, false); err != nil {
					t.Fatal(err)
				}
			}
			settle := func() {
				settlePhone(tt)
				settlePhone(tt) // a phone's sheet comes up in the second
			}
			s.navigate(env.Subs, "")
			settle()
			w, h := windowSize(tt)
			bar := float32(20)
			if name == "phone" {
				bar = 90 // of tabs, over the end of the page
			}
			inView := func(name string) bool {
				r, ok := tt.Find(name)
				return ok && r.Y >= 60 && r.Y+r.H <= h-bar
			}
			if inView("很多 19") {
				t.Fatal("the list fits in the window")
			}
			s.navigate(env.Subs, "import-url:https://new.example.com/sub\n新的订阅")
			settle()
			dialog, ok := tt.AccessByRole(ui.RoleDialog, i18n.T("从链接导入"))
			if !ok {
				t.Fatalf("no dialog: %q", tt.Texts())
			}
			for _, a := range tt.AccessAll() {
				if in := a.Bounds; a.Role == ui.RoleButton && a.Name == i18n.T("导入") && in.X > dialog.Bounds.X && in.Y > dialog.Bounds.Y && in.Y+in.H < dialog.Bounds.Y+dialog.Bounds.H {
					tt.ClickAt(in.X+in.W/2, in.Y+in.H/2)
					break
				}
			}
			settle()
			if s, _ := tt.AccessByRole(ui.RoleDialog, i18n.T("从链接导入")); s.Bounds.H > 0 {
				t.Fatalf("the dialog is still open: %+v %q", s, tt.Texts())
			}
			if !inView("新的订阅") {
				t.Errorf("the one imported from a link is out of view: %q", tt.Texts())
			}
			tt.Scroll(w-100, h/2, 0, -9000)
			settle()
			if inView("新的订阅") {
				t.Fatal("still in view at the top")
			}
			had := len(api.Subscriptions())
			s.importFiles([]string{"/tmp/dropped.yaml"})
			settle()
			all := api.Subscriptions()
			if len(all) != had+1 || !inView(all[had].Name) {
				t.Errorf("the one from a file is out of view: %q", tt.Texts())
			}
		})
	}
}

// TestDarkLinksReadable: a link on a card has 4.5:1, light and dark, where the
// ground of a button (Accent) as its ink would not.
func TestDarkLinksReadable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		_, s, tt := newTest(t)
		tt.SetDark(dark)
		s.navigate(env.Settings, "about")
		resize(tt, 1180, 4000)
		links := 0
		for _, e := range layoutOf(tt) {
			if e.text != i18n.T("Mihomo 源代码") && e.text != i18n.T("许可证") {
				continue
			}
			links++
			if r := contrastOf(e.ink.Over(e.ground), e.ground); r < 4.5 {
				t.Errorf("dark %v: %q, %v on %v, is %.1f:1", dark, e.text, e.ink, e.ground, r)
			}
		}
		if links != 2 {
			t.Errorf("dark %v: %d links", dark, links)
		}
	}
}

// TestDoneSavesWhatIsComposed: × of the settings' dialogs, and 测试连接 in one,
// save what an input method still composes in a field, too.
func TestDoneSavesWhatIsComposed(t *testing.T) {
	for _, button := range []string{"关闭", "测试连接"} {
		api, s, tt := newTabletSketch(t, 1180, 820)
		s.navigate(env.Settings, "sync")
		resize(tt, 1180, 4000)
		click(t, tt, i18n.T("配置…"))
		settlePhone(tt)
		typeIn(t, tt, "用户名", "me")
		tt.Compose("我", 1)
		settlePhone(tt)
		click(t, tt, i18n.T(button))
		settlePhone(tt)
		if got := api.Settings().WebDAV.User; got != "me我" {
			t.Errorf("%s: saved %q", button, got)
		}
		if open := tt.HasText(i18n.T("保留份数")); open != (button == "测试连接") {
			t.Errorf("%s: open %v", button, open)
		}
	}
}
