package env_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

var rowForms = []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone}

// rowDialog is a dialog of rows, 460 wide and on a phone 390.
func rowDialog(form env.Form, scale float32, ok env.Btn, rows func(c *ui.Context)) *dialogTest {
	w, h := 700, 900
	if form == env.FormPhone {
		w, h = 390, 844
	}
	ok.Label = "保存"
	return newDialogTest(form, w, h, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}}, func(c *ui.Context, open *bool) {
		env.Dialog(c, open, env.DialogOptions{Title: "表单", Enter: true, OK: &ok}, func() { rows(c) }, nil)
	})
}

func (d *dialogTest) text(t *testing.T, s string) ui.Rect {
	t.Helper()
	r, ok := d.Find(s)
	if !ok {
		t.Fatalf("no %q: %q", s, d.Texts())
	}
	return r
}

// label is where a field's label shows.
func (d *dialogTest) label(t *testing.T, s string) ui.Rect {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleText && a.Name == s {
			return a.Bounds
		}
	}
	t.Fatalf("no label %q", s)
	return ui.Rect{}
}

func (d *dialogTest) placeholder(role ui.Role, name string) string {
	a, _ := d.AccessByRole(role, name)
	return a.Placeholder
}

func (d *dialogTest) press(x, y float32) {
	d.ClickAt(x, y)
	d.settle()
}

func clearOf(a, b ui.Rect) bool {
	return a.X+a.W <= b.X+0.5 || b.X+b.W <= a.X+0.5 || a.Y+a.H <= b.Y+0.5 || b.Y+b.H <= a.Y+0.5
}

// TestRowsFit: in every language, small and large, on every form, a row is as
// high as it is to be, what a finger taps is 44 at least, and nothing goes past
// its block or over what is beside it.
func TestRowsFit(t *testing.T) {
	const longNode = "🇯🇵 日本 东京 IEPL 专线 03 | 三网优化 | x1.5 倍率 07"
	langOrder := []string{"zh", "en", "ja", "ko"}
	for fi, form := range rowForms {
		for li, lang := range langOrder {
			w := rowLangs[lang]
			scales := []float32{1, 2}
			if fi == 0 && li == 0 {
				scales = []float32{1, 1.4, 2}
			}
			for _, scale := range scales {
				wrongs := []bool{(fi+li)%2 == 1}
				if scale == 2 || (fi == 0 && li == 0) {
					wrongs = []bool{false, true}
				}
				for _, wrong := range wrongs {
					t.Run(fmt.Sprintf("%v/%s/%v/wrong %v", form, lang, scale, wrong), func(t *testing.T) {
						wide := 700
						if form == env.FormPhone {
							wide = 360
						}
						v := newRowValues()
						d := newDialogTest(form, wide, 4000, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}},
							func(c *ui.Context, open *bool) { rowSheet(c, open, w, v, wrong) })
						p := d.at(t, ui.RoleDialog, w.title)
						pad := float32(20)
						if form == env.FormDesktop {
							pad = 22
						}
						rows := 0
						for _, a := range d.AccessAll() {
							b := a.Bounds
							if a.Role == ui.RoleDialog || a.Name == "" || b.W == 0 || b.Y < p.Y || b.Y+b.H > p.Y+p.H {
								continue
							}
							if b.X < p.X+pad-0.5 || b.X+b.W > p.X+p.W-pad+0.5 {
								t.Errorf("%v %q goes past the content: %+v in %+v", a.Role, a.Name, b, p)
							}
							switch a.Role {
							case ui.RoleButton, ui.RoleMenuButton, ui.RoleSwitch, ui.RoleTextField:
								if rows++; form != env.FormDesktop && (b.H < env.TouchSize-0.1 || b.W < env.TouchSize-0.1) {
									t.Errorf("a finger has only %+v for %v %q", b, a.Role, a.Name)
								}
							}
						}
						if rows < 16 {
							t.Fatalf("only %d controls were looked at", rows)
						}
						// The texts, and what is beside them.
						beside := []ui.Rect{d.at(t, ui.RoleButton, w.paste)}
						// (Of a row that is one thing to press only what is beside its label
						// can be found.)
						for _, s := range []string{"VMess", w.name, w.server, w.port, w.limit, w.remark, w.udpNote, w.everyValue, longNode, "86 ms", w.group, w.note} {
							beside = append(beside, d.text(t, s))
						}
						for _, s := range []string{w.everyValue, longNode} {
							if v, row := d.text(t, s), d.at(t, ui.RoleMenuButton, w.every); scale < 1.5 && v.W > row.W*0.62 {
								t.Errorf("%q leaves its label no room: %+v in %+v", s, v, row)
							}
						}
						if wrong {
							beside = append(beside, d.text(t, w.noNode), d.text(t, w.bad))
						}
						for i, a := range beside {
							for _, b := range beside[:i] {
								if !clearOf(a, b) {
									t.Errorf("%+v lies over %+v", a, b)
								}
							}
						}
						if scale > 1 || wrong {
							return
						}
						row, input := float32(52), float32(64)
						if form == env.FormDesktop {
							row, input = 44, 32
						}
						if b := d.at(t, ui.RoleMenuButton, w.proto); !about(b.H, row) {
							t.Errorf("a choice is %v high, want %v", b.H, row)
						}
						if b := d.at(t, ui.RoleSwitch, w.udp); !about(b.H, row) {
							t.Errorf("a switch is %v high, want %v", b.H, row)
						}
						if b := d.at(t, ui.RoleButton, w.add); !about(b.H, row) {
							t.Errorf("an action is %v high, want %v", b.H, row)
						}
						if b := d.at(t, ui.RoleTextField, w.name); !about(b.H, input) {
							t.Errorf("a field is %v high, want %v", b.H, input)
						}
					})
				}
			}
		}
	}
}

// TestRowsLarge: a choice's value is beside its label, and with text at one and
// a half times its size under it.
func TestRowsLarge(t *testing.T) {
	for _, form := range rowForms {
		for _, scale := range []float32{1, 1.4, 1.5, 2} {
			d := rowDialog(form, scale, env.Btn{}, func(c *ui.Context) {
				env.RowGroup(c, func() {
					env.RowChoice(c, env.RowChoiceOptions{Label: "更新", Value: "每天", Options: []string{"每天"}})
				})
			})
			row, value := d.at(t, ui.RoleMenuButton, "更新"), d.text(t, "每天")
			free := row.H - value.H - 8 // over the value, but for the row's padding
			if under := value.X < row.X+20 && value.Y >= row.Y+free-0.5 && free > value.H; under != (scale >= 1.5) {
				t.Errorf("form %v at %v: the value %+v in %+v", form, scale, value, row)
			}
			if beside := value.X > row.X+row.W/2 && about(value.Y+value.H/2, row.Y+row.H/2); beside != (scale < 1.5) {
				t.Errorf("form %v at %v: the value %+v in %+v", form, scale, value, row)
			}
		}
	}
}

// TestRowLabels: on a computer the labels before the fields are as wide as the
// widest of all blocks, from 92 to 168; one that needs more takes a second line.
func TestRowLabels(t *testing.T) {
	const long = "ダウンロードの制限時間を秒で指定"
	for _, tc := range []struct {
		name, other string
		scale, want float32 // 0: as wide as other
	}{
		{"short", "端口", 1, 92},
		{"middle", "Download timeout", 1, 0},
		{"long", long, 1, 168},
		{"large", long, 2, 168},
	} {
		for _, last := range []bool{false, true} { // the widest is in the second block
			t.Run(fmt.Sprintf("%s/last %v", tc.name, last), func(t *testing.T) {
				one, two := tc.other, "名称"
				if last {
					one, two = two, one
				}
				d := rowDialog(env.FormDesktop, tc.scale, env.Btn{}, func(c *ui.Context) {
					env.RowGroup(c, func() { env.RowInput(c, new(string), env.RowInputOptions{Label: one}) })
					env.RowGroup(c, func() {
						env.RowInput(c, new(string), env.RowInputOptions{Label: two})
						// It has a row to itself and does not count.
						env.RowSwitch(c, "ダウンロードしてからすぐにインストールする", "", new(bool))
					})
				})
				a, b := d.at(t, ui.RoleTextField, one), d.at(t, ui.RoleTextField, two)
				label := d.text(t, tc.other)
				got := a.X - label.X - 12
				if a.X != b.X || a.W != b.W {
					t.Errorf("the fields are not in line: %+v, %+v", a, b)
				}
				if tc.want > 0 && !about(got, tc.want) || got < 91.5 || got > 168.5 {
					t.Errorf("the labels have %v, want %v", got, tc.want)
				}
				if tc.want == 0 && (got < 93 || got > 130) {
					t.Errorf("the labels have %v: not what the text needs", got)
				}
				if label.X+label.W > a.X-11.5 {
					t.Errorf("the label %+v runs into its field %+v", label, a)
				}
				// On two lines where 168 is too little.
				if short := d.text(t, "名称"); (label.H > short.H*1.5) != (tc.want == 168) {
					t.Errorf("the label is %v high, one of a line %v", label.H, short.H)
				}
			})
		}
	}
}

// TestRowInputTap: a tap anywhere in a field's row is one on the field, whose
// label is over it for a finger, and a click on the label on a computer.
func TestRowInputTap(t *testing.T) {
	for _, form := range rowForms {
		for _, lines := range []int{0, 3} {
			t.Run(fmt.Sprintf("%v/%d lines", form, lines), func(t *testing.T) {
				d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
					env.RowGroup(c, func() {
						env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
						env.RowInput(c, new(string), env.RowInputOptions{Label: "链接", Placeholder: "https://", Lines: lines})
						env.RowSwitch(c, "启用", "", new(bool))
					})
				})
				top, end := d.at(t, ui.RoleTextField, "名称"), d.at(t, ui.RoleSwitch, "启用")
				label, in := d.label(t, "链接"), d.at(t, ui.RoleTextField, "链接")
				d.press(in.X+in.W/2, in.Y+in.H/2)
				inside, _ := d.TextCaret()
				if form != env.FormDesktop {
					label.X += 16
				} else if lines > 0 {
					label.Y += 8
				}
				points := [][2]float32{{label.X + 2, label.Y + label.H/2}, {in.X + in.W - 4, in.Y + in.H/2}}
				if form == env.FormDesktop {
					if label.X+label.W > in.X || lines == 0 && !about(label.Y+label.H/2, in.Y+in.H/2) || label.Y-inside.Y > 2 || inside.Y-label.Y > 2 {
						t.Errorf("the label %+v is not beside the field %+v", label, in)
					}
				} else {
					if label.Y+label.H > inside.Y+0.5 || label.X-inside.X > 2 || inside.X-label.X > 2 {
						t.Errorf("the label %+v is not over %+v", label, inside)
					}
					y0, y1 := top.Y+top.H, end.Y
					points = append(points, [2]float32{end.X + 2, y0 + 2}, [2]float32{end.X + end.W - 2, y0 + 2},
						[2]float32{end.X + 2, y1 - 2}, [2]float32{end.X + end.W - 2, y1 - 2},
						[2]float32{end.X + end.W/2, y1 - 2}, [2]float32{end.X + end.W/2, label.Y + label.H + 1})
				}
				for _, at := range points {
					d.press(top.X+top.W/2, top.Y+top.H/2)
					if !d.focused(ui.RoleTextField, "名称") {
						t.Fatal("名称 does not have the focus")
					}
					d.press(at[0], at[1])
					if !d.focused(ui.RoleTextField, "链接") {
						t.Errorf("a tap at %v does not reach the field %+v", at, in)
					}
					if form != env.FormDesktop { // nor does one make the keyboard go and come
						d.FingerDown(at[0], at[1])
						d.Frame()
						if !d.focused(ui.RoleTextField, "链接") {
							t.Errorf("a finger at %v takes the focus from the field", at)
						}
						d.FingerUp(at[0], at[1])
						d.settle()
					}
				}
			})
		}
	}
}

// TestRowError: submitted, the first row that is wrong comes into view and gets
// the focus; its reason is in its row, in the placeholder's place, and goes as
// soon as the value changes, or something is composed.
func TestRowError(t *testing.T) {
	const why = "链接要以 http:// 或 https:// 开头"
	for _, form := range rowForms {
		for _, start := range []string{"", "sub.example"} {
			t.Run(fmt.Sprintf("%v/%q", form, start), func(t *testing.T) {
				link, linkErr, portErr, node, nodeErr, picking := start, "", "", "", "", false
				d := rowDialog(form, 1, env.Btn{OnClick: func() { linkErr, portErr, nodeErr = why, "端口不对", "还没有选择" }}, func(c *ui.Context) {
					env.RowGroup(c, func() {
						env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
						env.RowInput(c, &link, env.RowInputOptions{Label: "链接", Placeholder: "https://", Err: linkErr})
						env.RowInput(c, new(string), env.RowInputOptions{Label: "端口", Placeholder: "443", Err: portErr})
						env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Value: node, Empty: "选择节点", Err: nodeErr, Open: &picking})
					})
					for i := range 12 {
						env.RowGroup(c.Key(i), func() { env.RowSwitch(c, fmt.Sprint("开关", i), "", new(bool)) })
					}
				})
				// Scrolled to its end, the wrong rows are out of sight.
				p := d.at(t, ui.RoleDialog, "表单")
				for range 10 {
					d.Scroll(p.X+p.W/2, p.Y+p.H/2, 0, 200)
					d.Frame()
				}
				head := d.at(t, ui.RoleHeading, "表单")
				if a, _ := d.AccessByRole(ui.RoleTextField, "链接"); !a.Offscreen {
					t.Fatalf("链接 is still in sight: %+v", a)
				}
				d.click(t, "保存")
				in, reason := d.at(t, ui.RoleTextField, "链接"), d.text(t, why)
				if in.Y < head.Y+head.H || !d.focused(ui.RoleTextField, "链接") {
					t.Errorf("the first wrong row is at %+v, under the title %+v; focus %v", in, head, d.focused(ui.RoleTextField, "链接"))
				}
				if a, _ := d.AccessByRole(ui.RoleTextField, "链接"); !a.Invalid {
					t.Error("a screen reader is not told")
				}
				if a, b := d.placeholder(ui.RoleTextField, "链接"), d.placeholder(ui.RoleTextField, "端口"); a != "" || b != "" || d.HasText("选择节点") {
					t.Errorf("a placeholder is beside a reason: %q, %q, %q", a, b, d.Texts())
				}
				port := d.at(t, ui.RoleTextField, "端口")
				if next := port.Y; reason.Y+reason.H > next || reason.X < in.X-16.5 || form != env.FormDesktop && reason.Y < d.label(t, "链接").Y+d.label(t, "链接").H-0.5 {
					t.Errorf("the reason %+v is not in its row %+v, before %v", reason, in, next)
				}
				if empty := reason.Y+reason.H <= in.Y+in.H+0.5; empty != (start == "") {
					t.Errorf("the reason %+v and the field %+v", reason, in)
				}
				if choice, says := d.at(t, ui.RoleButton, "落地"), d.text(t, "还没有选择"); says.Y < choice.Y || says.Y+says.H > choice.Y+choice.H {
					t.Errorf("the choice's reason %+v is not in it: %+v", says, choice)
				}
				if high := port.Y - in.Y; start == "" && !about(high, map[bool]float32{true: 44, false: 64}[form == env.FormDesktop]) {
					t.Errorf("the row is %v high with the reason in the placeholder's place", high)
				}
				// It goes though the page still says so, and comes back as it is
				// submitted again.
				d.Compose("机", 1)
				d.Frame()
				if d.HasText(why) {
					t.Error("it stays while something is composed")
				}
				d.Compose("", 0)
				d.Type("x")
				d.Frame()
				if link != start+"x" && link != "x"+start {
					t.Fatalf("the field holds %q", link)
				}
				if d.HasText(why) || !d.HasText("端口不对") || !d.HasText("还没有选择") {
					t.Errorf("after an edit: %q", d.Texts())
				}
				if a, _ := d.AccessByRole(ui.RoleTextField, "链接"); a.Invalid {
					t.Error("a screen reader still hears it")
				}
				node = "东京 03"
				d.settle()
				if d.HasText("还没有选择") {
					t.Error("the choice's reason stays after one is chosen")
				}
				d.click(t, "保存")
				if !d.HasText(why) {
					t.Error("submitted again it says nothing")
				}
				linkErr = ""
				d.settle()
				if d.HasText(why) {
					t.Error("the page took it back, and it stays")
				}
			})
		}
	}
	t.Run("a choice first", func(t *testing.T) {
		bad, picking := "", false
		d := rowDialog(env.FormDesktop, 1, env.Btn{OnClick: func() { bad = "还没有选择" }}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
				env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Err: bad, Open: &picking})
				env.RowInput(c, new(string), env.RowInputOptions{Label: "端口", Err: bad})
			})
		})
		d.click(t, "保存")
		if !d.focused(ui.RoleButton, "落地") {
			t.Error("落地 does not have the focus")
		}
	})
	t.Run("not submitted", func(t *testing.T) {
		bad := ""
		d := rowDialog(env.FormDesktop, 1, env.Btn{}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
				env.RowInput(c, new(string), env.RowInputOptions{Label: "端口", Err: bad})
			})
		})
		bad = "端口不对"
		d.settle()
		if !d.HasText(bad) || !d.focused(ui.RoleTextField, "名称") {
			t.Errorf("it takes the focus from the field one types in: %q", d.Texts())
		}
	})
}

// TestRowErrorLater: what a page finds wrong without being asked, in a dialog
// opened after another was submitted, leaves the focus where one types.
func TestRowErrorLater(t *testing.T) {
	bad := ""
	d := rowDialog(env.FormDesktop, 1, env.Btn{OnClick: func() {}}, func(c *ui.Context) {
		env.RowGroup(c, func() {
			env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
			env.RowInput(c, new(string), env.RowInputOptions{Label: "端口", Err: bad})
		})
	})
	d.click(t, "保存")
	d.open = false
	d.settle()
	d.open = true
	d.settle()
	bad = "端口不对"
	d.settle()
	if !d.HasText(bad) || !d.focused(ui.RoleTextField, "名称") {
		t.Errorf("端口 takes the focus: %q", d.Texts())
	}
}

// TestRowsDrawn: a line parts two rows, from their text to the block's edge; a
// red ring is around what is wrong, one of the accent around the field with the
// focus: on a computer around the field, else around its row.
func TestRowsDrawn(t *testing.T) {
	for _, form := range rowForms {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%v/dark %v", form, dark), func(t *testing.T) {
				var k env.TokenSet
				d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
					k = *env.Tokens(c)
					env.RowGroup(c, func() {
						env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
						env.RowInput(c, new(string), env.RowInputOptions{Label: "端口", Err: "端口不对"})
						env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Err: "还没有选择", Open: new(bool)})
						env.RowSwitch(c, "启用", "", new(bool))
						env.RowSwitch(c, "通过代理", "", new(bool))
					})
					env.RowGroup(c, func() { env.RowAction(c, env.Btn{Label: "删除", Kind: env.Danger}) })
				})
				d.SetDark(dark)
				name := d.at(t, ui.RoleTextField, "名称")
				d.press(name.X+name.W/2, name.Y+name.H/2)
				img := d.fullImage()
				has := func(what string, x, y float32, want ui.Color) {
					t.Helper()
					if got := img.RGBAAt(int(x), int(y)); apart(ui.Color{R: got.R, G: got.G, B: got.B}, want) > 12 {
						t.Errorf("%s at %v, %v is %v, want %v", what, x, y, got, want)
					}
				}
				one, two := d.at(t, ui.RoleSwitch, "启用"), d.at(t, ui.RoleSwitch, "通过代理")
				pad := float32(16)
				if form == env.FormDesktop {
					pad = 14
				}
				mid := one.X + one.W/2
				line, found := two.Y, false // it may be drawn over two points
				for y := int(line) - 1; y <= int(line)+1; y++ {
					got := img.RGBAAt(int(mid), y)
					if c := (ui.Color{R: got.R, G: got.G, B: got.B}); apart(c, k.FloatSunk) >= apart(k.SunkHair, k.FloatSunk)/3 {
						found = true
					}
					has("before the line", one.X+pad-4, float32(y), k.FloatSunk)
				}
				if !found {
					t.Errorf("no line at %v", line)
				}
				first := d.at(t, ui.RoleButton, "删除")
				has("over the first row", first.X+first.W/2, first.Y+1, k.FloatSunk)

				// A ring is around the row, 3 inside, whose field starts at 16, or
				// around the box.
				inset := float32(3 - 16)
				if form == env.FormDesktop {
					inset = 0
				}
				port, choice := d.at(t, ui.RoleTextField, "端口"), d.at(t, ui.RoleButton, "落地")
				near := func(what string, x, y float32, want ui.Color) {
					t.Helper()
					best := 999
					for dx := float32(-1); dx <= 2; dx++ {
						got := img.RGBAAt(int(x+dx), int(y))
						best = min(best, apart(ui.Color{R: got.R, G: got.G, B: got.B}, want))
					}
					if best > 60 {
						t.Errorf("%s: no ring at %v, %v (%d off)", what, x, y, best)
					}
				}
				near("the focus", name.X+inset, name.Y+name.H/2, k.Accent)
				near("the wrong field", port.X+inset, port.Y+port.H/2, k.Bad)
				near("the wrong choice", choice.X+3, choice.Y+choice.H/2, k.Bad)
				reds := 0
				for y := int(first.Y); y < int(first.Y+first.H); y++ {
					for x := int(first.X); x < int(first.X+first.W); x++ {
						got := img.RGBAAt(x, y)
						if apart(ui.Color{R: got.R, G: got.G, B: got.B}, k.BadText) < 40 {
							reds++
						}
					}
				}
				if reds == 0 {
					t.Error("删除 is not red")
				}
			})
		}
	}
}

// TestRowsDisabled: a row that cannot be used is faint, all of it, and takes
// nothing.
func TestRowsDisabled(t *testing.T) {
	for _, form := range rowForms {
		off, text, on, open, ran, picked := true, "", false, false, 0, -1
		d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowInput(c, &text, env.RowInputOptions{Label: "名称", Disabled: off, Button: &env.Btn{Label: "粘贴", OnClick: func() { ran++ }}})
				env.RowChoice(c, env.RowChoiceOptions{Label: "协议", Value: "a", Options: []string{"a", "b"}, OnPick: func(i int) { picked = i }, Disabled: off})
				env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Open: &open, Disabled: off})
				env.RowSwitch(c, "启用", "", &on).Disabled(off)
				env.RowAction(c, env.Btn{Label: "测试", OnClick: func() { ran++ }, Disabled: off})
			})
		})
		rows := []struct {
			role ui.Role
			name string
		}{{ui.RoleTextField, "名称"}, {ui.RoleMenuButton, "协议"}, {ui.RoleButton, "落地"}, {ui.RoleSwitch, "启用"}, {ui.RoleButton, "测试"}, {ui.RoleButton, "粘贴"}}
		ink := map[string]int{}
		for _, r := range rows {
			if a, ok := d.AccessByRole(r.role, r.name); !ok || !a.Disabled {
				t.Errorf("form %v: %q is not disabled", form, r.name)
			}
			ink[r.name] = darkest(d, d.text(t, r.name))
			b := d.at(t, r.role, r.name)
			d.press(b.X+b.W/2, b.Y+b.H/2)
			d.Type("x")
			d.Key(0, ui.KeyEscape)
			d.open = true
			d.settle()
		}
		if text != "" || on || open || ran != 0 || picked != -1 || d.HasText("b") {
			t.Errorf("form %v: %q, on %v, open %v, %d runs, picked %d", form, text, on, open, ran, picked)
		}
		off = false
		d.settle()
		for _, r := range rows {
			if now := darkest(d, d.text(t, r.name)); now > ink[r.name]-40 {
				t.Errorf("form %v: %q was not faint: %d, usable %d", form, r.name, ink[r.name], now)
			}
		}
	}
}

// TestRowChoicePick: a row that opens a list to search tells of the choice, and
// is else as the other choices are: its name, its value, why it is wrong, faint
// and without use, and what is composed as it is pressed.
func TestRowChoicePick(t *testing.T) {
	const why = "第 2 跳还没有选择"
	for _, form := range rowForms {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			node, bad, off, changes, host := "", "", true, 0, ""
			d := rowDialog(form, 1, env.Btn{OnClick: func() { bad = why }}, func(c *ui.Context) {
				env.RowGroup(c, func() {
					env.RowInput(c, &host, env.RowInputOptions{Label: "服务器"})
					value := node // of this build, as pages do that work it out
					if env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Value: node, Empty: "选择节点", Err: bad, Disabled: off,
						Pick: &env.PickOptions{Title: "选择节点", Items: pickNodes(30), Value: &value}}).Changed() {
						node, bad = value, ""
						changes++
					}
				})
			})
			p := &pickTest{Tester: d.Tester}
			press := func() {
				t.Helper()
				b := d.at(t, ui.RolePopUpButton, "落地")
				d.FingerDown(b.X+b.W/2, b.Y+b.H/2)
				d.Frame()
				d.FingerUp(b.X+b.W/2, b.Y+b.H/2)
				d.settle()
			}
			if a, ok := d.AccessByRole(ui.RolePopUpButton, "落地"); !ok || !a.Disabled || a.Value != "选择节点" || a.HasPopup != ui.PopupListBox {
				t.Errorf("turned off it reads as %+v", a)
			}
			faint := darkest(d, d.text(t, "落地"))
			if press(); p.shows() {
				t.Error("turned off it opens")
			}
			off = false
			d.settle()
			if now := darkest(d, d.text(t, "落地")); now > faint-40 {
				t.Errorf("it was not faint: %d, usable %d", faint, now)
			}
			d.click(t, "保存")
			if a, _ := d.AccessByRole(ui.RolePopUpButton, "落地"); !d.HasText(why) || !a.Invalid || !a.Focused {
				t.Errorf("%q does not show, or it reads as %+v", why, a)
			}
			in := d.at(t, ui.RoleTextField, "服务器")
			d.press(in.X+in.W/2, in.Y+in.H/2)
			d.Compose("nas", 3)
			d.Frame()
			press()
			if host != "nas" || !p.shows() {
				t.Fatalf("composed, the field holds %q, the list is open %v", host, p.shows())
			}
			p.choose(t, "香港 004")
			a, _ := d.AccessByRole(ui.RolePopUpButton, "落地")
			if node != "香港 004" || changes != 1 || a.Value != node || !a.Focused || p.shows() || d.HasText(why) || host != "nas" {
				t.Errorf("chose %q, %d changes; it reads as %+v; the list is open %v, the reason shows %v, the field holds %q", node, changes, a, p.shows(), d.HasText(why), host)
			}
		})
	}
}

// TestRowChoiceMany: a choice of more than eight is searched, of eight a menu.
// Either tells the page which one it was, of two with one name too, and is
// nothing chosen where the value is none of them.
func TestRowChoiceMany(t *testing.T) {
	const why = "请选择一个订阅。"
	for _, at := range pickPlaces {
		for _, n := range []int{8, 9} {
			t.Run(fmt.Sprintf("%s/%d", at.name, n), func(t *testing.T) {
				var options []string
				for i := range n {
					options = append(options, fmt.Sprintf("机场 %d", i+1))
				}
				options[6] = options[5]
				value, bad, off, open, picks := "已删除", why, true, true, []int{}
				rows := func(c *ui.Context) {
					env.RowGroup(c, func() {
						env.RowChoice(c, env.RowChoiceOptions{Label: "切换到", Value: value, Empty: "请选择", Err: bad, Disabled: off, Options: options,
							OnPick: func(i int) { value, bad, picks = options[i], "", append(picks, i) }})
					})
				}
				w, h := windowOf(at.form)
				p := &pickTest{Tester: ui.NewTesterWith(envtest.Themed(at.form, func(c *ui.Context) {
					if !at.inside {
						ui.Column(c).Fill().Padding(100, 20).Children(func() { rows(c) })
						return
					}
					ui.Box(c).Fill()
					env.Dialog(c, &open, env.DialogOptions{Title: "添加规则", OK: &env.Btn{Label: "添加"}}, func() { rows(c) }, nil)
				}), w, h, ui.TesterOptions{})}
				p.settle()
				row := func() ui.AccessInfo {
					t.Helper()
					for _, a := range p.AccessAll() {
						if a.Name == "切换到" && (a.Role == ui.RolePopUpButton || a.Role == ui.RoleMenuButton) {
							return a
						}
					}
					t.Fatalf("no row: %q", p.Texts())
					return ui.AccessInfo{}
				}
				press := func() {
					t.Helper()
					b := row().Bounds
					p.ClickAt(b.X+b.W-20, b.Y+b.H/2)
					p.settle()
				}
				if a := row(); a.Value != "已删除" || !a.Disabled {
					t.Errorf("turned off it reads as %+v", a)
				}
				if press(); p.shows() || p.Menu() != nil {
					t.Error("turned off it opens")
				}
				off = false
				p.settle()
				if a := row(); !a.Invalid || !p.HasText(why) {
					t.Errorf("%q does not show, or it reads as %+v", why, a)
				}
				press()
				if n == 8 {
					if p.shows() || len(p.Menu()) != 8 {
						t.Fatalf("of 8 it shows %q, a search %v", p.Menu(), p.shows())
					}
					if err := p.ChooseMenuItem("机场 4"); err != nil {
						t.Fatal(err)
					}
				} else {
					if !p.shows() || p.Menu() != nil {
						t.Fatalf("of 9 it shows %q, a search %v", p.Menu(), p.shows())
					}
					for _, a := range p.AccessAll() {
						if a.Role == ui.RoleRadio && a.Checked {
							t.Errorf("%q is ticked", a.Name)
						}
					}
					p.search(t, "4")
					if got := p.found(); !slices.Equal(got, []string{"机场 4"}) {
						t.Errorf("“4” finds %q", got)
					}
					p.choose(t, "机场 4")
				}
				p.settle()
				if a := row(); value != "机场 4" || !slices.Equal(picks, []int{3}) || a.Value != value || a.Invalid || n == 9 && !a.Focused || p.HasText(why) || p.shows() {
					t.Errorf("chose %q, %v; it reads as %+v", value, picks, a)
				}
				if n == 8 {
					return
				}
				// The same one again is no choice, and the second of a name the second.
				press()
				if !p.item(t, "机场 4").Checked {
					t.Error("the choice is not ticked")
				}
				p.choose(t, "机场 4")
				if len(picks) != 1 {
					t.Errorf("the same one again is told: %v", picks)
				}
				press()
				p.search(t, "机场 6")
				var same []ui.AccessInfo
				for _, a := range p.AccessAll() {
					if a.Role == ui.RoleRadio && a.Name == "机场 6" {
						same = append(same, a)
					}
				}
				if len(same) != 2 {
					t.Fatalf("%d of one name", len(same))
				}
				p.ClickAt(same[1].Bounds.X+20, same[1].Bounds.Y+same[1].Bounds.H/2)
				p.settle()
				if !slices.Equal(picks, []int{3, 6}) {
					t.Errorf("the second of a name: %v", picks)
				}
				// A list that is open stays one as they get fewer, and the choice
				// goes by the name.
				press()
				options = options[2:6]
				p.settle()
				p.settle()
				if !p.shows() {
					t.Fatal("the list is gone")
				}
				p.choose(t, "机场 5")
				if value != "机场 5" || !slices.Equal(picks, []int{3, 6, 2}) || !row().Focused {
					t.Errorf("4 left: %q, %v", value, picks)
				}
				if press(); p.shows() || len(p.Menu()) != 4 {
					t.Errorf("of 4 it opens %q", p.Menu())
				}
			})
		}
	}
}

// TestRowChoiceManyKeys: Enter opens the list, what is typed searches it, and
// Enter again takes what it finds.
func TestRowChoiceManyKeys(t *testing.T) {
	var options []string
	for i := range 20 {
		options = append(options, fmt.Sprintf("机场 %d", i+1))
	}
	at := 0
	d := rowDialog(env.FormDesktop, 1, env.Btn{}, func(c *ui.Context) {
		env.RowGroup(c, func() {
			env.RowChoice(c, env.RowChoiceOptions{Label: "切换到", Value: options[at], Options: options, OnPick: func(i int) { at = i }})
		})
	})
	p := &pickTest{Tester: d.Tester}
	for range 10 {
		if a, _ := d.AccessByRole(ui.RolePopUpButton, "切换到"); a.Focused {
			break
		}
		d.Key(0, ui.KeyTab)
	}
	d.Key(0, ui.KeyEnter)
	d.settle()
	if !p.shows() {
		t.Fatal("Enter opens no list")
	}
	d.Type("17")
	d.settle()
	d.Key(0, ui.KeyEnter)
	d.settle()
	if a, _ := d.AccessByRole(ui.RolePopUpButton, "切换到"); at != 16 || p.shows() || !a.Focused || !d.open {
		t.Errorf("chose %d; the list is open %v; the row reads as %+v; the dialog is open %v", at, p.shows(), a, d.open)
	}
}

// darkest is how dark the darkest point in r is, from 0.
func darkest(d *dialogTest, r ui.Rect) int {
	img, least := d.fullImage(), 255
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := img.RGBAAt(x, y)
			least = min(least, (int(p.R)+int(p.G)+int(p.B))/3)
		}
	}
	return least
}

// TestRowChoice: pressed anywhere, a choice opens its options at the row's end,
// or tells the page to open a list of its own.
func TestRowChoice(t *testing.T) {
	for _, form := range rowForms {
		options, i, picks, open := []string{"每 6 小时", "每天", "每周"}, 1, 0, false
		d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowChoice(c, env.RowChoiceOptions{Label: "更新", Value: options[i], Options: options, OnPick: func(n int) { i = n; picks++ }})
				env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Empty: "选择节点", Open: &open})
			})
		})
		row := d.at(t, ui.RoleMenuButton, "更新")
		if a, _ := d.AccessByRole(ui.RoleMenuButton, "更新"); a.Value != "每天" {
			t.Errorf("form %v: its value is %q", form, a.Value)
		}
		if v := d.text(t, "每天"); v.X < row.X+row.W/2 {
			t.Errorf("form %v: the value %+v is not at the end of %+v", form, v, row)
		}
		d.press(row.X+8, row.Y+6)
		item, ok := d.Find("每周")
		if !ok {
			t.Fatalf("form %v: no menu: %q", form, d.Texts())
		}
		if item.X < row.X+row.W-220 || item.Y < row.Y+row.H && item.Y+item.H > row.Y {
			t.Errorf("form %v: the option %+v is not under the end of %+v", form, item, row)
		}
		d.press(item.X+2, item.Y+item.H/2)
		if i != 2 || picks != 1 || !d.HasText("每周") || d.HasText("每天") {
			t.Errorf("form %v: chosen %d, %d times: %q", form, i, picks, d.Texts())
		}
		// The one that is chosen already is no choice.
		d.press(row.X+row.W-8, row.Y+row.H-4)
		var again ui.Rect
		for _, a := range d.AccessAll() {
			if a.Name == "每周" && a.Role == ui.RoleMenuItemCheckBox {
				again = a.Bounds
			}
		}
		d.press(again.X+again.W/2, again.Y+again.H/2)
		if picks != 1 {
			t.Errorf("form %v: the same one again is told", form)
		}
		d.Key(0, ui.KeyEscape)
		d.open = true
		d.settle()

		a, _ := d.AccessByRole(ui.RoleButton, "落地")
		if a.HasPopup != ui.PopupDialog || a.Expanded || a.Value != "选择节点" {
			t.Errorf("form %v: %+v", form, a)
		}
		d.press(a.Bounds.X+8, a.Bounds.Y+a.Bounds.H-6)
		if a, _ = d.AccessByRole(ui.RoleButton, "落地"); !open || !a.Expanded {
			t.Errorf("form %v: open %v, %+v", form, open, a)
		}
	}
}

// TestRowSwitch: a press anywhere in its row turns a switch, once, and so does
// Space; a screen reader finds one switch, with its explanation.
func TestRowSwitch(t *testing.T) {
	for _, form := range rowForms {
		on, told := false, 0
		d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				if env.RowSwitch(c, "启用", "说明", &on).Changed() {
					told++
				}
			})
		})
		n := 0
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleSwitch {
				if n++; a.Description != "说明" || a.Checked {
					t.Errorf("form %v: %+v", form, a)
				}
			}
		}
		if n != 1 {
			t.Errorf("form %v: %d switches", form, n)
		}
		b := d.at(t, ui.RoleSwitch, "启用")
		for i, x := range []float32{b.X + 3, b.X + b.W - 30} { // the knob too
			d.press(x, b.Y+b.H/2)
			if want := i == 0; on != want || told != i+1 {
				t.Errorf("form %v, at %v: on %v, told %d times", form, x, on, told)
			}
			if a, _ := d.AccessByRole(ui.RoleSwitch, "启用"); a.Checked != on {
				t.Errorf("form %v: a screen reader hears %v", form, a.Checked)
			}
		}
		if form == env.FormDesktop {
			d.Key(0, ui.KeySpace)
			d.settle()
			if !on {
				t.Error("Space does not turn it")
			}
		}
	}
}

// TestRowAction: it runs wherever it is pressed; what came of it is at its end,
// and under its label where it needs the room.
func TestRowAction(t *testing.T) {
	const long = "连不上服务器：sub.example.com 没有响应。检查网址、用户名和密码，然后再试一次。这里还有更多的说明，一行放不下"
	for _, form := range rowForms {
		ran, says := 0, "已连上"
		d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowAction(c, env.Btn{Label: "测试连接", OnClick: func() { ran++ }}, env.RowResult{Text: says})
			})
		})
		b, pad := d.at(t, ui.RoleButton, "测试连接"), float32(16)
		if form == env.FormDesktop {
			pad = 14
		}
		d.press(b.X+8, b.Y+6)
		d.press(b.X+b.W-8, b.Y+b.H-6)
		if ran != 2 {
			t.Errorf("form %v: %d runs", form, ran)
		}
		if r := d.text(t, says); !about(r.X+r.W, b.X+b.W-pad) || !about(r.Y+r.H/2, b.Y+b.H/2) {
			t.Errorf("form %v: the result %+v is not at the end of %+v", form, r, b)
		}
		says = long
		d.settle()
		b = d.at(t, ui.RoleButton, "测试连接")
		if r := d.text(t, says); !about(r.X, b.X+pad) || r.Y < b.Y+20 || r.X+r.W > b.X+b.W-pad+0.5 || r.Y+r.H > b.Y+b.H-7.5 {
			t.Errorf("form %v: the long result %+v, the row %+v", form, r, b)
		}
	}
}

// TestRowsKeepTheKeyboard: on a phone and a tablet the other rows, and the
// button in a field's own, leave the focus in the field, and with it the
// keyboard.
func TestRowsKeepTheKeyboard(t *testing.T) {
	for _, form := range []env.Form{env.FormTablet, env.FormPhone} {
		open := false
		d := rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowInput(c, new(string), env.RowInputOptions{Label: "名称", Button: &env.Btn{Label: "粘贴"}})
				env.RowSwitch(c, "启用", "", new(bool))
				env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Open: &open})
				env.RowAction(c, env.Btn{Label: "测试"})
			})
		})
		in := d.at(t, ui.RoleTextField, "名称")
		d.press(in.X+in.W/2, in.Y+in.H/2)
		for _, r := range []struct {
			role ui.Role
			name string
		}{{ui.RoleButton, "粘贴"}, {ui.RoleSwitch, "启用"}, {ui.RoleButton, "落地"}, {ui.RoleButton, "测试"}} {
			b := d.at(t, r.role, r.name)
			d.FingerDown(b.X+b.W/2, b.Y+b.H/2)
			d.Frame()
			d.FingerUp(b.X+b.W/2, b.Y+b.H/2)
			d.settle()
			if up, _ := d.TextInputActive(); !up || !d.focused(ui.RoleTextField, "名称") {
				t.Errorf("form %v: the keyboard goes with a tap on %q", form, r.name)
			}
		}
	}
}

// TestRowsStayThemselves: a row that comes above a field takes neither its
// focus nor what is composed in it; two rows may have the same label.
func TestRowsStayThemselves(t *testing.T) {
	more, a, b := false, "", ""
	d := rowDialog(env.FormDesktop, 1, env.Btn{}, func(c *ui.Context) {
		env.RowGroup(c, func() {
			if more {
				env.RowInput(c, new(string), env.RowInputOptions{Label: "用户名"})
			}
			env.RowInput(c, &a, env.RowInputOptions{Label: "密码"})
			env.RowInput(c, &b, env.RowInputOptions{Label: "密码"})
		})
	})
	d.Type("1")
	more = true
	d.settle()
	d.Type("2")
	d.settle()
	if a != "12" || b != "" {
		t.Errorf("typed %q and %q", a, b)
	}
}

// TestRowInputSubmits: Enter in a row's field is the dialog's OK, which finds
// what an input method still composes, but in one of several lines a new line.
func TestRowInputSubmits(t *testing.T) {
	name, text, got := "", "", []string(nil)
	d := rowDialog(env.FormDesktop, 1, env.Btn{OnClick: func() { got = append(got, name) }}, func(c *ui.Context) {
		env.RowGroup(c, func() {
			env.RowInput(c, &name, env.RowInputOptions{Label: "名称"})
			env.RowInput(c, &text, env.RowInputOptions{Label: "说明", Lines: 2})
		})
	})
	d.Type("a")
	d.Key(0, ui.KeyEnter)
	d.settle()
	if len(got) != 1 || got[0] != "a" {
		t.Fatalf("Enter submits %q", got)
	}
	d.Compose("机场", 2)
	d.Frame()
	d.click(t, "保存")
	if len(got) != 2 || got[1] != "a机场" {
		t.Errorf("the button submits %q", got)
	}
	// What is only shown stays as it is, as a request to send again.
	text = "a\u2006b"
	d.settle()
	if text != "a\u2006b" {
		t.Errorf("shown, the text turned into %q", text)
	}
	text = ""
	d.settle()
	in := d.at(t, ui.RoleTextField, "说明")
	d.press(in.X+in.W/2, in.Y+in.H/2)
	d.Type("b")
	d.Key(0, ui.KeyEnter)
	d.settle()
	if len(got) != 2 || text != "b\n" {
		t.Errorf("Enter in several lines: %q, submitted %q", text, got)
	}
}

// TestRowsOnAPage: outside a dialog a block is a card, and its rows work as
// well; a page opens at its top though a row is wrong.
func TestRowsOnAPage(t *testing.T) {
	for _, form := range rowForms {
		name, on := "", false
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
			ui.Scroll(c).Fill().Children(func() {
				for i := range 20 {
					env.RowGroup(c.Key(i), func() { env.RowSwitch(c, fmt.Sprint("开关", i), "", &on) })
				}
				env.RowGroup(c, func() { env.RowInput(c, &name, env.RowInputOptions{Label: "名称", Err: "不能为空"}) })
			})
		}), 390, 600)
		tt.Frame()
		tt.Frame()
		if b, _ := tt.AccessByRole(ui.RoleSwitch, "开关0"); b.Bounds.Y < 0 || b.Bounds.H == 0 {
			t.Errorf("form %v: the page does not open at its top: %+v", form, b)
		}
		if err := tt.Click("开关0"); err != nil || !on {
			t.Errorf("form %v: on %v, %v", form, on, err)
		}
	}
}

// TestRowErrorOutlivesRow: an error that went as the value changed stays gone
// where its row was away meanwhile: another layer took its place, or its block
// was folded. One that still holds is there again. As the dialog closes all of
// it is forgotten.
func TestRowErrorOutlivesRow(t *testing.T) {
	for _, form := range rowForms {
		name, node, port, nameErr, nodeErr, portErr, picking, folded, bad := "", "", "", "", "", "", false, false, ""
		w, h := 700, 900
		if form == env.FormPhone {
			w, h = 390, 844
		}
		d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			o := env.DialogOptions{Title: "新建链路", OK: &env.Btn{Label: "保存", OnClick: func() {
				nameErr, nodeErr, portErr = "名称不能为空", "还没有选择", "端口不对"
			}}}
			if picking {
				// It has an OK of its own, which submits nothing of the first layer.
				o = env.DialogOptions{Title: "选择节点", Layer: 1, Back: func() { picking = false }, OK: &env.Btn{Label: "用它", OnClick: func() { node, picking = "东京 03", false }}}
			}
			env.Dialog(c, open, o, func() {
				if picking {
					env.RowGroup(c, func() { env.RowInput(c, new(string), env.RowInputOptions{Label: "名称", Err: bad}) })
					return
				}
				env.RowGroup(c, func() {
					env.RowInput(c, &name, env.RowInputOptions{Label: "名称", Err: nameErr})
					env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Value: node, Err: nodeErr, Open: &picking})
				})
				if !folded {
					env.RowGroup(c.Key("more"), func() { env.RowInput(c, &port, env.RowInputOptions{Label: "端口", Err: portErr}) })
				}
			}, nil)
		})
		shows := func(when string, want ...bool) {
			t.Helper()
			for i, s := range []string{"名称不能为空", "还没有选择", "端口不对"} {
				if d.HasText(s) != want[i] {
					t.Errorf("form %v, %s: %q shows %v: %q", form, when, s, !want[i], d.Texts())
				}
			}
		}
		d.click(t, "保存")
		shows("submitted", true, true, true)
		d.Type("a")
		d.settle()
		shows("typed", false, true, true)
		d.click(t, "落地")
		shows("in the other layer", false, false, false)
		if bad = "这一层的"; true {
			d.settle()
			if !d.HasText(bad) {
				t.Errorf("form %v: the other layer's field says nothing", form)
			}
		}
		d.click(t, "用它")
		if node == "" {
			t.Fatalf("form %v: nothing chosen", form)
		}
		shows("back", false, false, true)
		if d.focused(ui.RoleTextField, "端口") {
			t.Errorf("form %v: back, 端口 takes the focus", form)
		}
		folded = true
		d.settle()
		folded = false
		d.settle()
		shows("unfolded", false, false, true)
		in := d.at(t, ui.RoleTextField, "端口")
		d.press(in.X+in.W/2, in.Y+in.H/2)
		d.Type("1")
		d.settle()
		folded = true
		d.settle()
		folded = false
		d.settle()
		shows("unfolded after an edit", false, false, false)
		d.click(t, "保存")
		shows("submitted again", true, true, true)
		d.Type("b")
		d.settle()
		d.open = false
		d.settle()
		nameErr = ""
		d.open = true
		d.settle()
		nameErr = "名称不能为空"
		d.settle()
		shows("opened again", true, true, true)
	}
}

// TestRowPressComposed: what is composed as the button in a row, something to do
// or a choice is pressed is in the value it finds; it runs once, and the focus,
// with it the keyboard, stays in the field.
func TestRowPressComposed(t *testing.T) {
	for _, form := range rowForms {
		for _, what := range []string{"测试", "测试连接", "落地"} {
			for _, wanting := range []bool{false, true} { // it is disabled while the value is empty
				t.Run(fmt.Sprintf("%v/%s/%v", form, what, wanting), func(t *testing.T) {
					host, got, open := "", []string(nil), false
					run := func() { got = append(got, host) }
					start := "a"
					if wanting {
						start = ""
					}
					var d *dialogTest
					pressed, gone := false, false
					d = rowDialog(form, 1, env.Btn{}, func(c *ui.Context) {
						if pressed {
							up, _ := d.TextInputActive() // in the frame before
							gone = gone || !up
						}
						off := wanting && host == ""
						// Before the field and after it.
						env.RowGroup(c, func() {
							env.RowAction(c, env.Btn{Label: "测试连接", OnClick: run, Disabled: off})
							env.RowInput(c, &host, env.RowInputOptions{Label: "服务器", Button: &env.Btn{Label: "测试", OnClick: run, Disabled: off}})
							env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Open: &open, Disabled: off})
						})
						if open && len(got) == 0 {
							run()
						}
					})
					in := d.at(t, ui.RoleTextField, "服务器")
					d.press(in.X+in.W/2, in.Y+in.H/2)
					d.Type(start)
					d.Compose("nas", 3)
					d.Frame()
					b := d.at(t, ui.RoleButton, what)
					pressed = true
					d.FingerDown(b.X+b.W/2, b.Y+b.H/2)
					d.Frame()
					d.FingerUp(b.X+b.W/2, b.Y+b.H/2)
					d.settle()
					if gone && (form != env.FormDesktop || what == "测试") {
						t.Error("the keyboard goes and comes back")
					}
					if len(got) != 1 || got[0] != start+"nas" || host != start+"nas" {
						t.Errorf("it ran with %q, the field holds %q", got, host)
					}
					if form == env.FormDesktop && what != "测试" {
						return // a row of its own takes the focus there, by which the text is committed
					}
					if up, _ := d.TextInputActive(); !d.focused(ui.RoleTextField, "服务器") || !up {
						t.Errorf("the field lost the focus; keyboard %v", up)
					}
					d.Type("x")
					d.settle()
					if len(got) != 1 || host != start+"nasx" {
						t.Errorf("then: ran %q, holds %q", got, host)
					}
				})
			}
		}
	}
}

// TestRowPressSubmitsNothing: something to do, or the button in a row, neither
// brings back an error that went nor moves the focus; one that checks the fields
// says so, and has the same error show each time, with the focus.
func TestRowPressSubmitsNothing(t *testing.T) {
	for _, form := range rowForms {
		url, port, urlErr, portErr, pasted := "", "", "", "", 0
		d := rowDialog(form, 1, env.Btn{OnClick: func() { portErr = "端口不对" }}, func(c *ui.Context) {
			check := func() {
				if urlErr, portErr = "", ""; url == "" {
					urlErr = "先填网址"
					env.ShowErrors(c)
				}
			}
			env.RowGroup(c, func() {
				env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
				env.RowInput(c, &url, env.RowInputOptions{Label: "网址", Err: urlErr, Button: &env.Btn{Label: "测试", OnClick: check}})
				env.RowInput(c, &port, env.RowInputOptions{Label: "端口", Err: portErr, Button: &env.Btn{Label: "粘贴", OnClick: func() { pasted++ }}})
				env.RowAction(c, env.Btn{Label: "删除", Kind: env.Danger, OnClick: func() { pasted++ }})
				env.RowAction(c, env.Btn{Label: "测试连接", OnClick: check})
			})
		})
		d.click(t, "保存")
		d.Type("1")
		d.settle()
		if d.HasText("端口不对") {
			t.Fatalf("form %v: the error stays", form)
		}
		name := d.at(t, ui.RoleTextField, "名称")
		d.press(name.X+name.W/2, name.Y+name.H/2)
		d.click(t, "粘贴")
		if !d.focused(ui.RoleTextField, "名称") {
			t.Errorf("form %v: 粘贴 moves the focus", form)
		}
		d.click(t, "删除")
		if pasted != 2 || d.HasText("端口不对") || d.focused(ui.RoleTextField, "端口") {
			t.Errorf("form %v: %d runs: %q", form, pasted, d.Texts())
		}
		for _, what := range []string{"测试", "测试连接", "测试连接", "测试"} {
			d.click(t, what)
			if !d.HasText("先填网址") || !d.focused(ui.RoleTextField, "网址") {
				t.Errorf("form %v: %s: %q, focus %v", form, what, d.Texts(), d.focused(ui.RoleTextField, "网址"))
			}
			d.Type("a")
			d.settle()
			d.Key(0, ui.KeyBackspace)
			d.settle()
			if url != "" || d.HasText("先填网址") {
				t.Errorf("form %v: %q, the error stays after an edit", form, url)
			}
		}
	}
}

// TestRowResultRead: a screen reader finds what came of an action in its row,
// and reads it out as it comes, and again as it comes of another try.
func TestRowResultRead(t *testing.T) {
	r, busy, away := env.RowResult{Text: "上次已连上"}, false, false
	d := rowDialog(env.FormPhone, 1, env.Btn{}, func(c *ui.Context) {
		if !away {
			env.RowGroup(c, func() { env.RowAction(c, env.Btn{Label: "测试连接", Busy: busy}, r) })
		}
	})
	d.UseScreenReader()
	d.settle()
	for _, s := range d.Announcements() {
		if s == r.Text {
			t.Error("it reads out what was there already")
		}
	}
	told := func(when string, want ...string) {
		t.Helper()
		d.settle()
		if got := d.Announcements(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: it reads out %q, want %q", when, got, want)
		}
		if a, _ := d.AccessByRole(ui.RoleButton, "测试连接"); a.Value != r.Text {
			t.Errorf("%s: the row's value is %q, want %q", when, a.Value, r.Text)
		}
	}
	away = true
	d.settle()
	d.Announcements()
	away = false
	told("back with what it said before")
	r = env.RowResult{Text: "已连上"}
	told("connected", "已连上")
	busy = true
	told("busy")
	busy, r = false, env.RowResult{Text: "连不上服务器", Failed: true}
	told("failed", "连不上服务器")
	busy = true
	told("busy again")
	busy = false
	told("the same again", "连不上服务器")
	r = env.RowResult{}
	told("none")
}

// TestRowInputFont: a finger's rows are as high as their fields and lie edge to
// edge, whatever the font of the label. How high its lines are goes by its script
// and size, and is not what those of a digit are.
func TestRowInputFont(t *testing.T) {
	const why = "链接打不开"
	for _, form := range []env.Form{env.FormTablet, env.FormPhone} {
		for _, scale := range []float32{1, 1.3, 1.6, 2} {
			for _, label := range []string{"链接", "Link", "ลิงก์", "링크"} {
				for _, value := range []string{"", "abc"} {
					t.Run(fmt.Sprintf("%v/%v/%s/%q", form, scale, label, value), func(t *testing.T) {
						link, bad := value, ""
						d := rowDialog(form, scale, env.Btn{OnClick: func() { bad = why }}, func(c *ui.Context) {
							env.RowGroup(c, func() {
								env.RowInput(c, &link, env.RowInputOptions{Label: label, Err: bad})
								env.RowInput(c, new(string), env.RowInputOptions{Label: label + " 2"})
							})
						})
						one, two := d.at(t, ui.RoleTextField, label), d.at(t, ui.RoleTextField, label+" 2")
						if !about(one.Y+one.H, two.Y) || one.H < 63.5 || scale == 1 && !about(one.H, 64) {
							t.Errorf("the row %+v does not end where the next %+v begins", one, two)
						}
						d.click(t, "保存")
						one, two = d.at(t, ui.RoleTextField, label), d.at(t, ui.RoleTextField, label+" 2")
						if says := d.text(t, why); says.Y+says.H > two.Y+0.5 || value != "" && says.Y < one.Y+one.H-0.5 {
							t.Errorf("why it is wrong %+v is not between %+v and %+v", says, one, two)
						}
					})
				}
			}
		}
	}
}

// TestRowInputLong: more than a finger's field has room for leaves the space at
// its sides free, where its edges are, and does not go under its button.
func TestRowInputLong(t *testing.T) {
	const long = "https://sub.example.com/api/v1/client/subscribe?token=0123456789abcdef0123456789abcdef"
	for _, form := range []env.Form{env.FormTablet, env.FormPhone} {
		for _, bad := range []string{"", "链接打不开"} {
			for _, button := range []*env.Btn{nil, {Label: "粘贴"}} {
				t.Run(fmt.Sprintf("%v/%q/%v", form, bad, button != nil), func(t *testing.T) {
					var k env.TokenSet
					link := long
					d := rowDialog(form, 1, env.Btn{OnClick: func() {}}, func(c *ui.Context) {
						k = *env.Tokens(c)
						env.RowGroup(c, func() {
							env.RowInput(c, &link, env.RowInputOptions{Label: "链接", Err: bad, Button: button})
							env.RowSwitch(c, "启用", "", new(bool))
						})
					})
					row, in := d.at(t, ui.RoleSwitch, "启用"), d.at(t, ui.RoleTextField, "链接")
					d.press(in.X+in.W-20, in.Y+in.H-14)
					d.Key(0, ui.KeyEnd) // scrolled to its end, and to its start
					d.settle()
					end := row.X + row.W
					if button != nil {
						end = d.at(t, ui.RoleButton, "粘贴").X
					}
					for _, at := range []string{"end", "start"} {
						img, inked := d.fullImage(), 0
						// On the line of the text, from its label on: the ring turns
						// under it.
						label := d.label(t, "链接")
						from, to := label.Y+label.H, min(in.Y+in.H, row.Y-16)
						ink := func(x0, x1 float32) (n int) {
							for y := int(from); y < int(to); y++ {
								for x := int(x0); x < int(x1); x++ {
									p := img.RGBAAt(x, y)
									if apart(ui.Color{R: p.R, G: p.G, B: p.B}, k.FloatSunk) > 60 {
										n++
									}
								}
							}
							return n
						}
						if n := ink(row.X+5, row.X+15) + ink(end-14, end-5); n > 0 {
							t.Errorf("at its %s %d points show beside the text", at, n)
						}
						if inked = ink(row.X+17, end-17); inked < 100 {
							t.Errorf("at its %s there is no text: %d", at, inked)
						}
						d.Key(0, ui.KeyHome)
						d.settle()
					}
				})
			}
		}
	}
}

// TestRowErrorsOfOtherForms: submitting a dialog, or answering a confirmation,
// does nothing to the rows of the page under it, nor of the dialog under it.
func TestRowErrorsOfOtherForms(t *testing.T) {
	for _, form := range rowForms {
		for _, under := range []string{"page", "dialog"} {
			for _, over := range []string{"dialog", "alert"} {
				t.Run(fmt.Sprintf("%v/%s over a %s", form, over, under), func(t *testing.T) {
					name, bad, sub, answers := "", "", false, 0
					rows := func(c *ui.Context) {
						env.RowGroup(c.Key("g"), func() { env.RowInput(c, &name, env.RowInputOptions{Label: "名称", Err: bad}) })
					}
					save := env.Btn{Label: "保存", OnClick: func() { bad = "不能为空" }}
					d := newDialogTest(form, 700, 900, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
						if under == "page" {
							rows(c)
							env.SubmitButton(c, save)
						} else {
							env.Dialog(c, open, env.DialogOptions{Title: "表单", OK: &save}, func() { rows(c) }, nil)
						}
						if over == "alert" {
							if env.Alert(c, &sub, env.AlertOptions{Title: "删除？", OK: "确定", Danger: true}) {
								answers++
							}
							return
						}
						env.Dialog(c, &sub, env.DialogOptions{Title: "另一个", OK: &env.Btn{Label: "确定", OnClick: func() { answers++; sub = false }}}, func() {
							env.RowGroup(c, func() { env.RowInput(c, new(string), env.RowInputOptions{Label: "里面"}) })
						}, nil)
					})
					d.click(t, "保存")
					if !d.HasText("不能为空") || !d.focused(ui.RoleTextField, "名称") {
						t.Fatalf("submitted: %q, focus %v", d.Texts(), d.focused(ui.RoleTextField, "名称"))
					}
					d.Type("a")
					d.Key(0, ui.KeyTab) // the focus is elsewhere
					d.settle()
					sub = true
					d.settle()
					d.click(t, "确定")
					if answers != 1 || d.HasText("不能为空") || d.focused(ui.RoleTextField, "名称") {
						t.Errorf("%d answers: %q, focus %v", answers, d.Texts(), d.focused(ui.RoleTextField, "名称"))
					}
					d.click(t, "保存")
					if !d.HasText("不能为空") || !d.focused(ui.RoleTextField, "名称") {
						t.Errorf("its own does nothing: %q", d.Texts())
					}
				})
			}
		}
	}
}

// TestRowsOfAPageFolded: on a page, too, an error that went stays gone as its
// block is folded; it is forgotten as the page is left.
func TestRowsOfAPageFolded(t *testing.T) {
	name, away, folded := "", false, false
	d := newDialogTest(env.FormPhone, 390, 844, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
		if away {
			return
		}
		if !folded {
			env.RowGroup(c.Key("more"), func() { env.RowInput(c, &name, env.RowInputOptions{Label: "名称", Err: "不能为空"}) })
		}
		env.RowGroup(c.Key("rest"), func() { env.RowInput(c, new(string), env.RowInputOptions{Label: "端口"}) })
	})
	in := d.at(t, ui.RoleTextField, "名称")
	d.press(in.X+in.W/2, in.Y+in.H/2)
	d.Type("a")
	d.settle()
	for i, at := range []*bool{&folded, &away} {
		*at = true
		d.settle()
		*at = false
		d.settle()
		if d.HasText("不能为空") != (i == 1) {
			t.Errorf("%d: the error shows %v", i, i != 1)
		}
	}
}

// TestRowInputLongBesideButton: on a computer, too, a long text ends before the
// button in its row.
func TestRowInputLongBesideButton(t *testing.T) {
	link := "https://sub.example.com/api/v1/client/subscribe?token=0123456789abcdef0123456789abcdef"
	d := rowDialog(env.FormDesktop, 1, env.Btn{}, func(c *ui.Context) {
		env.RowGroup(c, func() {
			env.RowInput(c, &link, env.RowInputOptions{Label: "链接", Button: &env.Btn{Label: "粘贴"}})
			env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
		})
	})
	in, button, img := d.at(t, ui.RoleTextField, "链接"), d.at(t, ui.RoleButton, "粘贴"), d.fullImage()
	dark := func(x0, x1 float32) int {
		least := 255
		for y := int(in.Y + 6); y < int(in.Y+in.H-6); y++ {
			for x := int(x0); x < int(x1); x++ {
				least = min(least, int(img.RGBAAt(x, y).G))
			}
		}
		return least
	}
	if text, gap := dark(button.X-40, button.X-8), dark(button.X-5, button.X-1); text > 120 || gap < 200 {
		t.Errorf("before the button it is as dark as %d, the text %d", gap, text)
	}
}

// TestRowInputLinesUnderLabel: several lines, scrolled, do not go over the label
// a finger's field has over it, nor out of the row; a reason in an empty one is
// where its first line would be.
func TestRowInputLinesUnderLabel(t *testing.T) {
	for _, form := range []env.Form{env.FormTablet, env.FormPhone} {
		text, bad, line := "", "", float32(0)
		d := rowDialog(form, 1, env.Btn{OnClick: func() { bad = "不能为空" }}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowInput(c, &text, env.RowInputOptions{Label: "说明", Lines: 3, Err: bad})
				env.RowSwitch(c, "启用", "", new(bool))
			})
			// The label's line, which its font may draw a little lower.
			size, _ := env.TextStyle(c, env.TextCaption)
			_, line = c.MeasureText(0, ui.Span{Text: "说明", Size: size})
		})
		in := d.at(t, ui.RoleTextField, "说明")
		d.press(in.X+20, in.Y+10)
		first, _ := d.TextCaret()
		if gap := in.Y - d.text(t, "说明").Y - 10 - line; !about(gap, 4) {
			t.Errorf("form %v: the lines are %v under the label", form, gap)
		}
		d.click(t, "保存")
		if r := d.text(t, "不能为空"); r.Y < first.Y-2 || r.Y > first.Y+6 {
			t.Errorf("form %v: the reason is at %+v, the first line at %+v", form, r, first)
		}
		for range 8 {
			d.Type("一行")
			d.Key(0, ui.KeyEnter)
			d.Frame()
		}
		d.settle()
		// The text is cut off at the field's edges.
		in, label, next := d.at(t, ui.RoleTextField, "说明"), d.text(t, "说明"), d.at(t, ui.RoleSwitch, "启用")
		if in.Y < label.Y+label.H-0.5 || in.Y+in.H > next.Y-9.5 {
			t.Errorf("form %v: the lines %+v go over the label %+v or out of the row, which ends at %v", form, in, label, next.Y)
		}
	}
}

// TestRowErrorUnfolded: a row that was folded away as the form was submitted
// says what is wrong with it once it is there, and leaves the focus where it is.
func TestRowErrorUnfolded(t *testing.T) {
	for _, form := range rowForms {
		folded, bad := false, ""
		d := rowDialog(form, 1, env.Btn{OnClick: func() { bad = "端口不对" }}, func(c *ui.Context) {
			env.RowGroup(c, func() {
				env.RowInput(c, new(string), env.RowInputOptions{Label: "名称"})
				if !folded {
					env.RowInput(c, new(string), env.RowInputOptions{Label: "端口", Err: bad})
				}
			})
		})
		folded = true
		d.settle()
		in := d.at(t, ui.RoleTextField, "名称")
		d.press(in.X+in.W/2, in.Y+in.H/2)
		d.click(t, "保存")
		folded = false
		d.settle()
		if !d.HasText("端口不对") || !d.focused(ui.RoleTextField, "名称") {
			t.Errorf("form %v: %q, focus kept %v", form, d.Texts(), d.focused(ui.RoleTextField, "名称"))
		}
	}
}

// TestRowPressFindsErrors: the focus goes to the first row that is wrong, though
// the button that says so is before others that are, and though something was
// composed in another field.
func TestRowPressFindsErrors(t *testing.T) {
	for _, form := range rowForms {
		for _, typing := range []string{"", "名称", "说明"} {
			t.Run(fmt.Sprintf("%v/%q", form, typing), func(t *testing.T) {
				url, port, bad, ran := "", "", "", 0
				values := map[string]*string{"名称": new(string), "说明": new(string)}
				d := rowDialog(form, 1, env.Btn{OnClick: func() { bad = "不对" }}, func(c *ui.Context) {
					env.RowGroup(c, func() {
						env.RowInput(c, values["名称"], env.RowInputOptions{Label: "名称"})
						env.RowInput(c, &url, env.RowInputOptions{Label: "网址", Err: bad, Button: &env.Btn{Label: "测试", OnClick: func() { env.ShowErrors(c) }}})
						env.RowInput(c, &port, env.RowInputOptions{Label: "端口", Err: bad})
						env.RowInput(c, values["说明"], env.RowInputOptions{Label: "说明"})
						env.RowAction(c, env.Btn{Label: "不能用", Disabled: true, OnClick: func() { ran++ }})
					})
				})
				d.click(t, "保存")
				url, port = "a", "b"
				d.settle()
				if d.HasText("不对") {
					t.Fatal("the errors stay")
				}
				if typing != "" {
					in := d.at(t, ui.RoleTextField, typing)
					d.press(in.X+in.W/2, in.Y+in.H/2)
					d.Compose("机场", 2)
					d.Frame()
					b := d.at(t, ui.RoleButton, "不能用")
					d.press(b.X+b.W/2, b.Y+b.H/2)
					if ran != 0 {
						t.Error("what is disabled runs while something is composed")
					}
					d.press(in.X+in.W/2, in.Y+in.H/2)
					d.Compose("二", 1)
					d.Frame()
				}
				d.click(t, "测试")
				if !d.HasText("不对") || !d.focused(ui.RoleTextField, "网址") {
					t.Errorf("%q, focus %v", d.Texts(), d.focused(ui.RoleTextField, "网址"))
				}
				if typing != "" && len([]rune(*values[typing])) != 3 {
					t.Errorf("%s holds %q", typing, *values[typing])
				}
			})
		}
	}
}

// TestRowResultTone: why it failed is red, what came of it otherwise is not.
func TestRowResultTone(t *testing.T) {
	for _, failed := range []bool{false, true} {
		var k env.TokenSet
		d := rowDialog(env.FormDesktop, 1, env.Btn{}, func(c *ui.Context) {
			k = *env.Tokens(c)
			env.RowGroup(c, func() {
				env.RowAction(c, env.Btn{Label: "测试连接"}, env.RowResult{Text: "连不上服务器", Failed: failed})
			})
		})
		r, img, reds := d.text(t, "连不上服务器"), d.fullImage(), 0
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				p := img.RGBAAt(x, y)
				if apart(ui.Color{R: p.R, G: p.G, B: p.B}, k.BadText) < 40 {
					reds++
				}
			}
		}
		if (reds > 0) != failed {
			t.Errorf("failed %v: %d red points", failed, reds)
		}
	}
}
