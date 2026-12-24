package view

import (
	"fmt"
	"maps"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// connHeads are the titles of 连接's table and where they are.
func connHeads(tt *ui.Tester) map[string]ui.Rect {
	at := map[string]ui.Rect{}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleColumnHeader && a.Name != "" {
			at[a.Name] = a.Bounds
		}
	}
	return at
}

// connRows are the rows of 连接's table in view, from the top, and the place
// among them of the one chosen, -1 when none is.
func connRows(tt *ui.Tester) (rows []ui.Rect, chosen int) {
	chosen = -1
	for _, a := range tt.AccessAll() {
		if a.Role != ui.RoleRow || !a.Selectable || a.Bounds.H == 0 {
			continue
		}
		if a.Selected {
			chosen = len(rows)
		}
		rows = append(rows, a.Bounds)
	}
	return rows, chosen
}

// openConnDetail opens 连接 in a window w × h and the detail of the first row, and
// returns where the table's titles were before.
func openConnDetail(t *testing.T, s *Shell, tt *ui.Tester, w, h int) map[string]ui.Rect {
	t.Helper()
	tt.SetSize(w, h)
	s.navigate(env.Conns, "")
	settleFrames(tt)
	click(t, tt, i18n.T("主机")) // the rows then stay in their order
	settleFrames(tt)
	heads := connHeads(tt)
	rows, _ := connRows(tt)
	if len(heads) == 0 || len(rows) == 0 {
		t.Fatalf("no table: %q", tt.Texts())
	}
	tt.ClickAt(rows[0].X+60, rows[0].Y+rows[0].H/2)
	settleFrames(tt)
	if _, ok := connPanel(tt); !ok {
		t.Fatalf("no detail: %q", tt.Texts())
	}
	return heads
}

// connPanel is the left edge of the detail panel, if it shows.
func connPanel(tt *ui.Tester) (left float32, ok bool) {
	a, ok := tt.AccessByRole(ui.RoleSplitter, i18n.T("调整详情宽度"))
	return a.Bounds.X + a.Bounds.W/2, ok
}

// TestConnsDetailOver: at the minimum window the detail lies over the end of
// the table, which stays as it is: it has no scroll bar at its foot, which
// would cover the last row, and its rows are chosen with the keyboard and
// come into view. Escape and the panel's button close it.
func TestConnsDetailOver(t *testing.T) {
	_, s, tt := newSketch(t)
	heads := openConnDetail(t, s, tt, MinWidth, MinHeight)
	still := func(when string) {
		t.Helper()
		if got := connHeads(tt); !maps.Equal(got, heads) {
			t.Errorf("%s: the titles moved: %v, were %v", when, got, heads)
		}
	}
	still("opened")
	left, _ := connPanel(tt)
	last := heads[i18n.T("时长")]
	if last.W == 0 || left >= last.X+last.W {
		t.Errorf("the panel, from %v, is not over the table: %v", left, heads)
	}
	rows, chosen := connRows(tt)
	if chosen != 0 {
		t.Fatalf("row %d is chosen", chosen)
	}
	high := rows[0].H

	// A wheel turned sideways has nothing to move.
	tt.Scroll(rows[1].X+100, rows[1].Y+10, 300, 0)
	settleFrames(tt)
	still("scrolled sideways")

	// The last row is whole, on screen, and takes a click at its foot,
	// where a scroll bar would be.
	tt.Scroll(rows[1].X+100, rows[1].Y+10, 0, 5000)
	settleFrames(tt)
	rows, _ = connRows(tt)
	foot := rows[len(rows)-1]
	if foot.H != high || foot.Y+foot.H > MinHeight {
		t.Errorf("the last row is cut: %+v, a row is %v high", foot, high)
	}
	tt.ClickAt(foot.X+60, foot.Y+foot.H-3)
	settleFrames(tt)
	if _, chosen = connRows(tt); chosen != len(rows)-1 {
		t.Errorf("a click on the last row's foot chose %d of %d", chosen, len(rows))
	}

	// The keyboard goes through the rows, each whole in view as it is chosen.
	for _, key := range []ui.Key{ui.KeyHome, ui.KeyDown, ui.KeyDown, ui.KeyEnd, ui.KeyUp} {
		tt.Key(0, key)
		settleFrames(tt)
		rows, chosen = connRows(tt)
		if chosen < 0 || rows[chosen].H != high {
			t.Errorf("key %v: row %d of %v", key, chosen, rows)
		}
		if _, ok := connPanel(tt); !ok {
			t.Errorf("key %v closed the detail", key)
		}
	}
	still("chosen with the keyboard")

	// A press on the panel is not one on the row under it.
	r := rows[(chosen+1)%len(rows)]
	if chosen == len(rows)-1 {
		r = rows[0]
	}
	before := rows[chosen]
	tt.ClickAt(left+8, r.Y+r.H/2)
	settleFrames(tt)
	if rows, chosen = connRows(tt); chosen < 0 || rows[chosen] != before {
		t.Errorf("a click on the panel chose row %d", chosen)
	}

	tt.Key(0, ui.KeyEscape)
	settleFrames(tt)
	if _, ok := connPanel(tt); ok {
		t.Error("Escape did not close the detail")
	}
	if _, chosen = connRows(tt); chosen >= 0 {
		t.Errorf("row %d is still chosen", chosen)
	}
	still("closed")

	rows, _ = connRows(tt)
	tt.ClickAt(rows[0].X+60, rows[0].Y+high/2)
	settleFrames(tt)
	click(t, tt, i18n.T("关闭详情"))
	settleFrames(tt)
	if _, ok := connPanel(tt); ok {
		t.Error("the button did not close the detail")
	}
}

// TestConnsDetailRoom: whatever the window, opening the detail leaves out none
// of the table's columns and makes it scroll no way but down: it is beside the
// table where all fit there, over it elsewhere.
func TestConnsDetailRoom(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, win := range []struct {
		w, h   int
		tablet bool
		beside bool
	}{
		{w: MinWidth, h: MinHeight},
		{w: DefaultWidth, h: DefaultHeight},
		{w: 1680, h: 1050, beside: true},
		{w: 744, h: 1133, tablet: true},
		{w: 1180, h: 820, tablet: true},
		{w: 1600, h: 1000, tablet: true, beside: true},
	} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			t.Run(fmt.Sprintf("%dx%d-%v-%s", win.w, win.h, win.tablet, lang), func(t *testing.T) {
				api, s, tt := newSketch(t)
				if win.tablet {
					api, s, tt = newTabletSketch(t, win.w, win.h)
				}
				set := api.Settings()
				set.Language = lang
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				i18n.SetLang(lang)
				before := openConnDetail(t, s, tt, win.w, win.h)
				heads := connHeads(tt)
				left, _ := connPanel(tt)
				var end float32
				for name := range before {
					if _, ok := heads[name]; !ok {
						t.Errorf("%s was left out", name)
					}
					end = max(end, heads[name].X+heads[name].W)
				}
				if beside := end <= left; beside != win.beside {
					t.Errorf("beside: %v, want %v: the panel starts at %v, the titles end at %v", beside, win.beside, left, end)
				}
				if !win.beside && !maps.Equal(heads, before) {
					t.Errorf("the titles moved: %v, were %v", heads, before)
				}
				rows, _ := connRows(tt)
				tt.Scroll(rows[0].X+100, rows[0].Y+10, 300, 0)
				settleFrames(tt)
				if got := connHeads(tt); !maps.Equal(got, heads) {
					t.Errorf("the table scrolls sideways: %v, were %v", got, heads)
				}
			})
		}
	}
}
