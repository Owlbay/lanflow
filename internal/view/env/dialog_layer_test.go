package env_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// windowOf is a window's size for form.
func windowOf(form env.Form) (w, h int) {
	if form == env.FormPhone {
		return sheetW, sheetH
	}
	return 1000, 800
}

var dialogForms = []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone}

// has reports whether there is a button name.
func (d *dialogTest) has(name string) bool {
	_, ok := d.AccessByRole(ui.RoleButton, name)
	return ok
}

// focus has the keys bring the focus to the field name.
func (d *dialogTest) focus(t *testing.T, name string) {
	t.Helper()
	for range 12 {
		if d.focused(ui.RoleTextField, name) {
			return
		}
		d.Key(0, ui.KeyTab)
		d.Frame()
	}
	t.Fatalf("no way to %q", name)
}

// TestDialogCloseAsks: the × asks before changes are lost, as all but 取消 do.
func TestDialogCloseAsks(t *testing.T) {
	for _, form := range dialogForms {
		w, h := windowOf(form)
		changed := false
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			env.Dialog(c, open, env.DialogOptions{Title: "选择", Unsaved: changed}, func() { env.Text(c, env.TextBody, "内容") }, nil)
		})
		changed = true
		d.settle()
		d.click(t, "关闭")
		if !d.open || !d.HasText("放弃修改？") {
			t.Fatalf("form %v: × does not ask: open %v, %q", form, d.open, d.Texts())
		}
		d.click(t, "继续编辑")
		if !d.open || d.HasText("放弃修改？") {
			t.Errorf("form %v: 继续编辑: open %v, %q", form, d.open, d.Texts())
		}
		d.click(t, "关闭")
		d.click(t, "放弃")
		if d.open {
			t.Errorf("form %v: 放弃 does not close it", form)
		}
	}
}

// TestDialogLayerToLookAt: a layer to look at over a form has an arrow and no
// ×, which would close the form with it; the arrow has the focus, also from one
// such layer to the next.
func TestDialogLayerToLookAt(t *testing.T) {
	for _, form := range dialogForms {
		w, h := windowOf(form)
		layer := 0
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			o := env.DialogOptions{Title: fmt.Sprint("层", layer), Layer: layer, Unsaved: true, Copy: func() string { return "全文" }}
			if layer == 0 {
				o.OK = &env.Btn{Label: "保存"}
			} else {
				o.Back = func() { layer-- }
			}
			env.Dialog(c, open, o, func() { env.LongText(c, "全文", true) }, nil)
		})
		for layer = 1; layer <= 2; layer++ {
			d.settle()
			if d.has("关闭") || d.has("取消") || !d.focused(ui.RoleButton, "返回") {
				t.Errorf("form %v, layer %d: × %v, 取消 %v, the arrow has the focus %v", form, layer, d.has("关闭"), d.has("取消"), d.focused(ui.RoleButton, "返回"))
			}
			if d.Key(0, ui.KeyTab); d.focused(ui.RoleButton, "返回") {
				t.Fatalf("form %v: nothing else takes the focus", form)
			}
		}
		layer = 2
		d.settle()
		for _, want := range []int{1, 0} {
			d.click(t, "返回")
			if layer != want || !d.open || d.HasText("放弃修改？") {
				t.Fatalf("form %v: 返回: layer %d, want %d, open %v", form, layer, want, d.open)
			}
		}
		layer = 1
		d.settle()
		d.ClickAt(5, 5)
		d.settle()
		if !d.open || !d.HasText("放弃修改？") {
			t.Errorf("form %v: a press outside does not ask: open %v", form, d.open)
		}
	}
}

// TestDialogCancelGoesBack: 取消 in a layer goes back to the one before, and
// asks nothing, whatever that loses; with OnCancel it does that alone.
func TestDialogCancelGoesBack(t *testing.T) {
	for _, form := range dialogForms {
		for _, own := range []bool{false, true} {
			w, h := windowOf(form)
			layer, saved := 1, 0
			d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				o := env.DialogOptions{Title: "链路", Layer: layer, OK: &env.Btn{Label: "保存"}, Unsaved: true, BackLoses: true}
				if layer > 0 {
					o.Back = func() { layer = 0 }
					if own {
						o.OnCancel = func() { saved++ }
					}
				}
				env.Dialog(c, open, o, func() { env.Input(c, new(string), "").Label("名称") }, nil)
			})
			d.click(t, "取消")
			wantLayer, wantSaved := 0, 0
			if own {
				wantLayer, wantSaved = 1, 1
			}
			if !d.open || d.HasText("放弃修改？") || layer != wantLayer || saved != wantSaved {
				t.Errorf("form %v, OnCancel %v: open %v, layer %d, ran %d: %q", form, own, d.open, layer, saved, d.Texts())
			}
		}
	}
}

// TestDialogKeysCommit: ⌘/Ctrl+Enter submits what an input method composes with
// the rest, once, as the button does, also where the button waits for that very
// text; the field has the focus after it.
func TestDialogKeysCommit(t *testing.T) {
	for _, form := range dialogForms {
		for _, had := range []string{"", "旧名"} {
			t.Run(fmt.Sprintf("%v/%q", form, had), func(t *testing.T) {
				w, h := windowOf(form)
				name, got := had, []string(nil)
				d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
					now := name // as a page does, it submits what it knew as it was built
					env.Dialog(c, open, env.DialogOptions{Title: "重命名", OK: &env.Btn{Label: "保存", Disabled: name == "",
						OnClick: func() { got = append(got, now) }}}, func() {
						env.Input(c, &name, "").Label("名称")
					}, nil)
				})
				in := d.at(t, ui.RoleTextField, "名称")
				d.ClickAt(in.X+in.W-20, in.Y+in.H/2)
				d.Key(0, ui.KeyEnd)
				d.Compose("香港", 2)
				d.Frame()
				if name != had {
					t.Fatalf("the value is %q while composing", name)
				}
				d.Key(ui.Cmd, ui.KeyEnter)
				d.settle()
				if len(got) != 1 || got[0] != had+"香港" {
					t.Fatalf("submitted %q", got)
				}
				d.Type("2")
				d.settle()
				if name != had+"香港2" {
					t.Errorf("typed after it: %q", name)
				}
				d.Key(ui.Cmd, ui.KeyEnter)
				d.settle()
				if len(got) != 2 || got[1] != had+"香港2" {
					t.Errorf("submitted %q then", got)
				}
			})
		}
	}
}

// TestDialogLayerTakesNoSecondClick: what goes on to another layer, forward or
// back, does no more for being chosen twice; once the layer is there its buttons
// work.
func TestDialogLayerTakesNoSecondClick(t *testing.T) {
	for _, form := range dialogForms {
		for _, how := range []string{"double click", "slow second click", "⌘Enter twice"} {
			for _, name := range []string{"预览", "取消"} {
				if name == "取消" && how == "⌘Enter twice" {
					continue
				}
				t.Run(fmt.Sprintf("%v/%s/%s", form, how, name), func(t *testing.T) {
					w, h := windowOf(form)
					start := map[string]int{"预览": 0, "取消": 2}[name]
					layer, runs := start, 0
					d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
						o := env.DialogOptions{Title: "反馈", Layer: layer, OK: &env.Btn{Label: "预览", OnClick: func() { runs++; layer++ }}}
						if layer > 0 {
							o.Back = func() { runs++; layer-- }
						}
						env.Dialog(c, open, o, func() { env.Text(c, env.TextBody, "内容") }, nil)
					})
					b := d.at(t, ui.RoleButton, name)
					x, y := b.X+b.W/2, b.Y+b.H/2
					switch how {
					case "double click":
						d.ClickAt(x, y)
						d.Advance(100 * time.Millisecond)
						d.ClickAt(x, y)
					case "slow second click": // let go once the layer is there
						d.ClickAt(x, y)
						d.Advance(150 * time.Millisecond)
						d.Press(x, y)
						d.Advance(200 * time.Millisecond)
						d.Release(x, y)
					default:
						d.Key(ui.Cmd, ui.KeyEnter)
						d.Advance(100 * time.Millisecond)
						d.Key(ui.Cmd, ui.KeyEnter)
					}
					d.settle()
					if runs != 1 || !d.open {
						t.Fatalf("it ran %d times, open %v", runs, d.open)
					}
					if how == "⌘Enter twice" {
						d.Key(ui.Cmd, ui.KeyEnter)
						d.settle()
					} else {
						d.click(t, name)
					}
					if runs != 2 {
						t.Errorf("then it ran %d times, want 2", runs)
					}
				})
			}
		}
	}
}

// TestDialogEscapeOnce: a dialog to look at that the keys opened closes with
// one Escape, and shows no tip by itself; the pointer still brings one.
func TestDialogEscapeOnce(t *testing.T) {
	for _, layers := range []int{0, 1} {
		layer, first := 0, true
		d := newDialogTest(env.FormDesktop, 1000, 800, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			if first {
				first, *open = false, false
			}
			if env.Button(c, env.Btn{Label: "查看"}).Clicked() {
				*open, layer = true, layers
			}
			o := env.DialogOptions{Title: "配置", Layer: layer}
			if layer > 0 {
				o.Back = func() { layer = 0 }
			}
			env.Dialog(c, open, o, func() { env.LongText(c, "全文", true) }, nil)
		})
		d.Key(0, ui.KeyTab)
		d.Key(0, ui.KeyEnter)
		d.Advance(time.Second)
		d.settle()
		name := []string{"关闭", "返回"}[layers]
		tip := func() bool {
			for _, a := range d.AccessAll() {
				if a.Role == ui.RoleTooltip {
					return true
				}
			}
			return false
		}
		if !d.focused(ui.RoleButton, name) || tip() {
			t.Errorf("%s has the focus %v, its tip shows %v", name, d.focused(ui.RoleButton, name), tip())
		}
		for n := layers; n >= 0; n-- {
			d.Key(0, ui.KeyEscape)
			d.settle()
			if d.open != (n > 0) || layer != max(n-1, 0) {
				t.Fatalf("%d layers left: after one Escape open %v, layer %d", n, d.open, layer)
			}
		}
		d.open, layer = true, layers
		d.settle()
		b := d.at(t, ui.RoleButton, name)
		d.Move(b.X+b.W/2, b.Y+b.H/2)
		d.Frame()
		for range 20 {
			d.Advance(50 * time.Millisecond)
		}
		d.Frame()
		if !tip() {
			t.Errorf("no tip of %s under the pointer: %q", name, d.Texts())
		}
	}
}

// TestAlertSettles: a confirmation takes no answer but 取消 as it comes up, nor
// from a press that began then, and such a press does not leave the focus on it.
func TestAlertSettles(t *testing.T) {
	for _, form := range dialogForms {
		w, h := windowOf(form)
		runs, other := 0, 0
		var second func()
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			if env.Alert(c, open, env.AlertOptions{Title: "移除？", OK: "移除", Danger: true, OnCancel: second}) {
				runs++
			}
		})
		reopen := func() ui.Rect {
			d.open = false
			d.settle()
			d.open = true
			d.Frame()
			d.Advance(80 * time.Millisecond)
			return d.at(t, ui.RoleButton, "移除")
		}
		b := reopen()
		d.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		d.settle()
		if runs != 0 || !d.open || !d.focused(ui.RoleButton, "取消") {
			t.Errorf("form %v: at once: %d runs, open %v, 取消 has the focus %v", form, runs, d.open, d.focused(ui.RoleButton, "取消"))
		}
		b = reopen()
		d.Press(b.X+b.W/2, b.Y+b.H/2)
		d.Advance(500 * time.Millisecond)
		d.Release(b.X+b.W/2, b.Y+b.H/2)
		d.settle()
		if runs != 0 || !d.open {
			t.Errorf("form %v: a press that began at once: %d runs, open %v", form, runs, d.open)
		}
		d.click(t, "移除")
		if runs != 1 || d.open {
			t.Errorf("form %v: then: %d runs, open %v", form, runs, d.open)
		}
		reopen()
		no := d.at(t, ui.RoleButton, "取消")
		d.ClickAt(no.X+no.W/2, no.Y+no.H/2)
		d.settle()
		if d.open {
			t.Errorf("form %v: 取消 waits", form)
		}
		second = func() { other++ } // the other of two answers
		reopen()
		d.ClickAt(no.X+no.W/2, no.Y+no.H/2)
		d.settle()
		if other != 0 || !d.open {
			t.Errorf("form %v: the other answer at once: %d", form, other)
		}
	}
}

// TestDialogOnItsSide: a phone on its side leaves some 180 above its keyboard.
// The buttons stay in the sheet and apart, whatever the language and the size of
// the text, and a field shows whole; what else the page has beside the buttons,
// and why it failed, scroll with the fields.
func TestDialogOnItsSide(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN, i18n.JA, i18n.KO} {
		for _, scale := range []float32{1, 1.6, 2} {
			for _, extra := range []bool{false, true} {
				for _, back := range []bool{false, true} {
					label := "导入"
					if back { // the least room, and the most to put there
						label = "不加密导出"
					}
					t.Run(fmt.Sprintf("%s/%v/extra %v/back %v/%s", lang, scale, extra, back, label), func(t *testing.T) {
						i18n.SetLang(lang)
						no, yes, err := i18n.T("取消"), i18n.T(label), ""
						d := newDialogTest(env.FormPhone, 844, 390, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}}, func(c *ui.Context, open *bool) {
							o := env.DialogOptions{Title: i18n.T("从链接导入"), OK: &env.Btn{Label: yes}, Err: err}
							if back {
								o.Layer, o.Back = 1, func() {}
							}
							var foot func()
							if extra {
								foot = func() { env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("预览差异")}) }
							}
							env.Dialog(c, open, o, func() {
								env.Text(c, env.TextBodyStrong, i18n.T("订阅链接"))
								env.Input(c.Key("a"), new(string), "").Label("one")
								env.Text(c, env.TextBodyStrong, i18n.T("名称"))
								env.Input(c.Key("b"), new(string), "").Label("two")
							}, foot)
						})
						whole := d.at(t, ui.RoleTextField, "one").H
						check := func(field string) {
							t.Helper()
							p := d.at(t, ui.RoleDialog, i18n.T("从链接导入"))
							if p.Y < 7.9 || p.Y+p.H > 190.1 {
								t.Fatalf("the sheet is at %+v", p)
							}
							a, b := d.at(t, ui.RoleButton, no), d.at(t, ui.RoleButton, yes)
							for _, r := range []ui.Rect{a, b} {
								if r.H < env.TouchSize-0.1 || r.H > 64 || r.W < env.TouchSize || r.X < p.X+15 || r.X+r.W > p.X+p.W-15 || r.Y < p.Y || r.Y+r.H > p.Y+p.H {
									t.Errorf("a button at %+v in %+v", r, p)
								}
							}
							if a.X+a.W+7.9 > b.X || !about(a.Y, b.Y) {
								t.Errorf("取消 at %+v, %q at %+v", a, yes, b)
							}
							if field == "" {
								return
							}
							in, ok := d.AccessByRole(ui.RoleTextField, field)
							if !ok || in.Bounds.H < whole-1 || in.Bounds.Y < a.Y+a.H {
								t.Errorf("of the field %q shows %+v, %v high", field, in.Bounds, whole)
							}
						}
						d.SetInsets(0, 47, 200, 47)
						d.settle()
						if scale == 1 {
							check("one")
						}
						for _, field := range []string{"one", "two"} { // as it is typed in
							d.SetInsets(0, 47, 21, 47)
							d.settle()
							d.focus(t, field)
							d.SetInsets(0, 47, 200, 47)
							d.settle()
							check(field)
						}
						d.focus(t, "one")
						d.settle()
						err = "连不上 sub.example.com"
						d.settle()
						check("")
						p := d.at(t, ui.RoleDialog, i18n.T("从链接导入"))
						if why, ok := d.Find(err); !ok || why.Y+why.H > p.Y+p.H || why.Y < p.Y+44 {
							t.Errorf("why it failed at %+v (%v) in %+v", why, ok, p)
						}
						if extra {
							d.Scroll(p.X+p.W/2, p.Y+p.H-20, 0, 900)
							d.settle()
							if b := d.at(t, ui.RoleButton, i18n.T("预览差异")); b.H < env.TouchSize-0.1 || b.Y+b.H > p.Y+p.H {
								t.Errorf("what the page adds is at %+v in %+v", b, p)
							}
						}
					})
				}
			}
		}
	}
}

// TestDialogBusyExtra: while it works, what a page adds beside the buttons takes
// nothing either.
func TestDialogBusyExtra(t *testing.T) {
	for _, form := range dialogForms {
		w, h := windowOf(form)
		busy, runs := false, 0
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			env.Dialog(c, open, env.DialogOptions{Title: "编辑", OK: &env.Btn{Label: "保存", Busy: busy}}, func() {}, func() {
				env.Button(c, env.Btn{Label: "预览差异", OnClick: func() { runs++ }})
			})
		})
		d.click(t, "预览差异")
		busy = true
		d.settle()
		d.click(t, "预览差异")
		if runs != 1 {
			t.Errorf("form %v: it ran %d times", form, runs)
		}
	}
}

// TestAlertLongTitle: a question about a long name in large text scrolls, and
// leaves its buttons in it, also above the keyboard.
func TestAlertLongTitle(t *testing.T) {
	title := "解密 very-long-subdomain-name.with-many-labels.internal.corporate-network.example-company.com？"
	for _, win := range []struct {
		w, h int
		foot float32
	}{{390, 844, 34}, {844, 390, 21}, {844, 390, 200}} {
		for _, scale := range []float32{1, 1.6, 2} {
			d := newDialogTest(env.FormPhone, win.w, win.h, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}}, func(c *ui.Context, open *bool) {
				env.Alert(c, open, env.AlertOptions{Title: title, Body: "只匹配这个主机名。", OK: "重新生成"})
			})
			d.SetInsets(0, 0, win.foot, 0)
			d.settle()
			p := d.at(t, ui.RoleAlertDialog, title)
			if p.Y < 0 || p.Y+p.H > float32(win.h)-win.foot {
				t.Errorf("%+v, %v: it is at %+v", win, scale, p)
			}
			for _, name := range []string{"取消", "重新生成"} {
				if b := d.at(t, ui.RoleButton, name); b.H < env.TouchSize-0.1 || b.X < p.X || b.X+b.W > p.X+p.W || b.Y+b.H > p.Y+p.H-10 {
					t.Errorf("%+v, %v: %s at %+v in %+v", win, scale, name, b, p)
				}
			}
			if head, ok := d.AccessByRole(ui.RoleHeading, title); !ok || head.Bounds.H < 20 {
				t.Errorf("%+v, %v: the title shows %+v", win, scale, head.Bounds)
			}
		}
	}
}
