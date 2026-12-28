package view

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// dialogSnapshots are the dialogs of the snapshots, and one more whose row has
// little room for its field.
func dialogSnapshots() []snapshot {
	list := slices.DeleteFunc(slices.Clone(snapshots), func(sh snapshot) bool { return !strings.HasPrefix(sh.name, "dialog-") })
	return append(list, snapshot{name: "dialog-feedback-config", page: env.Settings, arg: "about", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		title := i18n.T("反馈上报")
		for range 30 {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton && a.Description == title && a.Bounds.H > 30 {
					tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
					tt.Frame()
					return
				}
			}
			tt.Scroll(600, MinHeight/2, 0, 120)
			tt.Frame()
		}
		t.Fatalf("no button: %q", tt.Texts())
	}})
}

// panelOf is the dialog on top, and what is in it.
func panelOf(tt *ui.Tester) (panel *laidOut, in []*laidOut) {
	all := layoutOf(tt)
	for _, e := range all {
		if e.role == ui.RoleDialog || e.role == ui.RoleAlertDialog {
			panel = e
		}
	}
	for _, e := range all {
		for o := e.outer; o != nil && panel != nil; o = o.outer {
			if o == panel {
				in = append(in, e)
				break
			}
		}
	}
	return panel, in
}

// staysInside fails where something of the dialog on top runs out of it: at a
// side, or, unless it scrolls, a control at its end.
func staysInside(t *testing.T, tt *ui.Tester) {
	t.Helper()
	panel, in := panelOf(tt)
	if panel == nil {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	p := panel.box
	for _, e := range in {
		if e.scrolls || e.clear || !e.tap && e.text == "" && e.fill.A == 0 {
			continue
		}
		if b := e.box; b.X < p.X+7 || b.X+b.W > p.X+p.W-7 {
			t.Errorf("%v is beside the panel %+v", e, p)
		} else if e.tap && e.top == 0 && b.Y+b.H > p.Y+p.H+0.5 {
			t.Errorf("%v is under the panel %+v", e, p)
		}
	}
}

// TestDialogsInside: whatever a dialog holds has room in its panel, in the
// smallest window and on a tablet held either way.
func TestDialogsInside(t *testing.T) {
	if raceEnabled {
		t.Skip("a hundred windows, one after the other")
	}
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, form := range []struct {
		name string
		w, h int
	}{{"desktop", MinWidth, MinHeight}, {"tablet", 1180, 820}, {"tablet upright", 820, 1180}} {
		for _, sh := range dialogSnapshots() {
			tablet := form.name != "desktop"
			if tablet && sh.desktop {
				continue
			}
			t.Run(form.name+"/"+sh.name, func(t *testing.T) {
				look, open := mobile.Automatic, newSketch
				if tablet {
					look = mobile.Cupertino
					open = func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, form.w, form.h) }
				}
				mobile.SetLook(look)
				api, s, tt := open(t)
				tt.SetSize(form.w, form.h)
				s.navigate(sh.page, sh.arg)
				tt.Frame()
				if sh.prep != nil {
					sh.prep(t, api, s, tt)
				}
				tt.Frame()
				pass(tt, time.Second)
				tt.Frame()
				staysInside(t, tt)
			})
		}
	}
}

// TestFormAboveKeyboard: with the keyboard up a phone on its side has some 180
// left for a form, and a small tablet and phone some 330. Its buttons stay in
// the panel, and the field that is typed in shows, in each language, however
// large the text.
func TestFormAboveKeyboard(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	field := func(t *testing.T, tt *ui.Tester) ui.AccessInfo {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleTextField {
				return a
			}
		}
		t.Fatalf("no field: %q", tt.Texts())
		return ui.AccessInfo{}
	}
	forms := []snapshot{
		{name: "import", page: env.Subs, arg: "import-url"},
		{name: "chain", page: env.Proxies, prep: chainError}, // has more beside its buttons
	}
	type window struct {
		name                string
		w, h                int
		side, top, bar, key float32 // key: how high the keyboard is
	}
	form := func(t *testing.T, w window, lang string, scale float32, form snapshot) {
		mobile.SetLook(mobile.Cupertino)
		i18n.SetLang(lang)
		api, s, tt := newPhoneSketch(t)
		if w.name == "tablet" {
			api, s, tt = newTabletSketch(t, w.w, w.h)
		}
		s.navigate(form.page, form.arg)
		tt.Frame()
		if form.prep != nil {
			form.prep(t, api, s, tt)
		}
		tt.SetPreferences(ui.Preferences{TextScale: scale})
		tt.SetSize(w.w, w.h)
		tt.SetInsets(w.top, w.side, w.bar, w.side)
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
		in := field(t, tt)
		tt.ClickAt(in.Bounds.X+20, in.Bounds.Y+in.Bounds.H/2)
		tt.SetInsets(w.top, w.side, w.key, w.side)
		for range 4 {
			tt.Frame()
			pass(tt, 200*time.Millisecond)
		}
		tt.Frame()
		staysInside(t, tt)
		panel, inside := panelOf(tt)
		for _, e := range inside {
			if e.cut && e.text == i18n.T("取消") {
				t.Errorf("%v is cut short", e)
			}
			// Nor does what scrolls go on under the keyboard, as on a phone on its
			// side the page does not either.
			if r, ok := tt.Find(e.text); w.side > 0 && e.text != "" && ok && r.H > 0 && r.Y+r.H > float32(w.h)-w.key+0.5 {
				t.Errorf("%v shows under the keyboard: %+v", e, r)
			}
		}
		p := panel.box
		if p.Y < w.top+7.9 || p.Y+p.H > float32(w.h)-w.key+0.1 {
			t.Errorf("the panel is at %+v", p)
		}
		if now := field(t, tt); now.Bounds.H < in.Bounds.H-1 || !now.Focused {
			t.Errorf("%+v of the field shows, was %+v; focused %v", now.Bounds, in.Bounds, now.Focused)
		}
	}
	for _, w := range []window{
		{name: "phone on its side", w: 844, h: 390, side: 47, bar: 21, key: 200},
		{name: "phone", w: 360, h: 640, top: 24, key: 270},
		{name: "tablet", w: 1133, h: 744, top: 24, bar: 20, key: 386},
	} {
		for _, lang := range append([]string{i18n.ZH}, translations...) {
			for _, scale := range []float32{1, 1.6, 2} {
				for _, sh := range forms {
					t.Run(fmt.Sprintf("%s/%s/%v/%s", w.name, lang, scale, sh.name), func(t *testing.T) { form(t, w, lang, scale, sh) })
				}
			}
		}
	}
}

// TestCodeHasRoom: an editor in a dialog has room on its own ground above its
// first line and under its last, before the line around it.
func TestCodeHasRoom(t *testing.T) {
	const room = 8
	names := map[string]string{"dialog-subs-config": "订阅配置", "dialog-override-editor": "覆写 YAML", "dialog-override-diff": "New text"}
	for _, d := range checkedDialogs {
		name, ok := names[d.name]
		if !ok {
			continue
		}
		delete(names, d.name)
		t.Run(d.name, func(t *testing.T) {
			api, s, tt := newTest(t)
			s.navigate(d.page, d.arg)
			tt.Frame()
			if d.prep != nil {
				d.prep(t, api, s, tt)
			}
			settle(tt)
			a, ok := tt.AccessByRole(ui.RoleTextField, name)
			if !ok {
				t.Fatalf("no editor %q: %q", name, tt.Texts())
			}
			img, box := tt.Image(), a.Bounds
			x := int(box.X + box.W/2)
			ground := img.RGBAAt(int(box.X+box.W)-20, int(box.Y+box.H)-4)
			for side, way := range map[string]int{"above": -1, "below": 1} {
				y := int(box.Y)
				if way > 0 {
					y = int(box.Y + box.H)
				}
				n := 1 // the pixel the edges share
				for ; n < 2*room && img.RGBAAt(x, y+n*way) == ground; n++ {
				}
				if n < room-1 || n > room+2 {
					t.Errorf("%s the editor at %+v the line is %d away, want %d", side, box, n, room)
				}
			}
		})
	}
	if len(names) > 0 {
		t.Errorf("not among checkedDialogs: %v", names)
	}
}
