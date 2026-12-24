package view

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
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

// TestDoneSavesWhatIsComposed: 完成 of the settings' dialogs saves what an
// input method still composes in a field, too.
func TestDoneSavesWhatIsComposed(t *testing.T) {
	api, s, tt := newTabletTest(t, 1180, 820)
	s.navigate(env.Settings, "sync")
	resize(tt, 1180, 4000)
	click(t, tt, i18n.T("配置…"))
	settlePhone(tt)
	typeIn(t, tt, "用户名", "me")
	tt.Compose("我", 1)
	settlePhone(tt)
	click(t, tt, i18n.T("完成"))
	settlePhone(tt)
	if got := api.Settings().WebDAV.User; got != "me我" {
		t.Errorf("saved %q", got)
	}
}
