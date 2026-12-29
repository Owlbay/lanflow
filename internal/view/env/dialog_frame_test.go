package env_test

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// dialogTest is a window with a dialog that build draws.
type dialogTest struct {
	*ui.Tester
	open bool
}

func newDialogTest(form env.Form, w, h int, o ui.TesterOptions, build func(c *ui.Context, open *bool)) *dialogTest {
	d := &dialogTest{open: true}
	view := envtest.Themed(form, func(c *ui.Context) {
		ui.Box(c).Fill()
		build(c, &d.open)
	})
	ready := false
	d.Tester = ui.NewTesterWith(func(c *ui.Context) {
		if ready {
			view(c)
		}
	}, w, h, o)
	d.SetScale(envtest.SketchScale)
	ready = true
	d.settle()
	return d
}

// fullImage renders the current frame at 1 pixel per DIP for pixel checks.
func (d *dialogTest) fullImage() *image.RGBA {
	d.SetScale(1)
	defer d.SetScale(envtest.SketchScale)
	return d.Image()
}

func (d *dialogTest) settle() {
	d.Frame()
	for range 12 {
		d.Advance(50 * time.Millisecond)
	}
	d.Frame()
}

func (d *dialogTest) at(t *testing.T, role ui.Role, name string) ui.Rect {
	t.Helper()
	a, ok := d.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %q: %q", name, d.Texts())
	}
	return a.Bounds
}

func (d *dialogTest) click(t *testing.T, name string) {
	t.Helper()
	b := d.at(t, ui.RoleButton, name)
	d.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	d.settle()
}

func (d *dialogTest) focused(role ui.Role, name string) bool {
	a, ok := d.AccessByRole(role, name)
	return ok && a.Focused
}

func about(a, b float32) bool { return a-b < 0.6 && b-a < 0.6 }

// TestDialogButtonsAtBottom: the buttons of a form and of a confirmation are
// under their content, 取消 before what the dialog is for, on every form; side
// by side as wide as one another on a phone held upright, at the right
// elsewhere, and one above the other where they have no room or the text is
// large. A phone's end 16 above its end, or above the keyboard.
func TestDialogButtonsAtBottom(t *testing.T) {
	const long = "ダウンロードしてインストールする"
	for _, tc := range []struct {
		name     string
		form     env.Form
		w, h     int
		scale    float32
		foot     float32 // the system's bar, or the keyboard
		label    string
		even     bool
		stack    bool
		alertW   float32
		dialogW  float32
		besideOK bool // the form's buttons are beside its title
	}{
		{name: "desktop", form: env.FormDesktop, w: 1400, h: 900, scale: 1, label: "导入", alertW: 400, dialogW: 460},
		{name: "tablet", form: env.FormTablet, w: 1180, h: 820, scale: 1, label: "导入", alertW: 400, dialogW: 460},
		{name: "tablet, keyboard", form: env.FormTablet, w: 1180, h: 820, scale: 1, foot: 400, label: "导入", alertW: 400, dialogW: 460},
		{name: "phone", form: env.FormPhone, w: 390, h: 844, scale: 1, foot: 34, label: "导入", even: true, alertW: 326, dialogW: 390},
		{name: "phone without a bar", form: env.FormPhone, w: 360, h: 780, scale: 1, label: "导入", even: true, alertW: 326, dialogW: 360},
		{name: "phone, keyboard", form: env.FormPhone, w: 390, h: 844, scale: 1, foot: 336, label: "导入", even: true, alertW: 326, dialogW: 390},
		{name: "phone on its side", form: env.FormPhone, w: 844, h: 390, scale: 1, foot: 21, label: "导入", alertW: 460, dialogW: 460},
		{name: "phone on its side, keyboard", form: env.FormPhone, w: 844, h: 390, scale: 1, foot: 200, label: "导入", alertW: 460, dialogW: 460, besideOK: true},
		{name: "phone, a long label", form: env.FormPhone, w: 360, h: 780, scale: 1, label: long + long[:3*8], stack: true, alertW: 326, dialogW: 360},
		{name: "phone, large text", form: env.FormPhone, w: 390, h: 844, scale: 1.6, foot: 34, label: "导入", stack: true, alertW: 358, dialogW: 390},
		{name: "desktop, large text", form: env.FormDesktop, w: 1400, h: 900, scale: 1.6, label: "导入", stack: true, alertW: 400, dialogW: 460},
	} {
		for _, alert := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/alert %v", tc.name, alert), func(t *testing.T) {
				role := ui.RoleDialog
				if alert {
					role = ui.RoleAlertDialog
				}
				d := newDialogTest(tc.form, tc.w, tc.h, ui.TesterOptions{Preferences: ui.Preferences{TextScale: tc.scale}}, func(c *ui.Context, open *bool) {
					if alert {
						env.Alert(c, open, env.AlertOptions{Title: "标题", Body: "内容", OK: tc.label, Danger: true})
						return
					}
					env.Dialog(c, open, env.DialogOptions{Title: "标题", OK: &env.Btn{Label: tc.label}}, func() {
						env.Text(c, env.TextBody, "内容")
					}, nil)
				})
				d.SetInsets(0, 0, tc.foot, 0)
				d.settle()
				p := d.at(t, role, "标题")
				head, no, yes := d.at(t, ui.RoleHeading, "标题"), d.at(t, ui.RoleButton, "取消"), d.at(t, ui.RoleButton, tc.label)
				body, _ := d.Find("内容")
				width := tc.dialogW
				if alert {
					width = tc.alertW
				}
				if !about(p.W, width) {
					t.Errorf("it is %v wide, want %v", p.W, width)
				}
				if mid := p.X + p.W/2; !about(mid, float32(tc.w)/2) {
					t.Errorf("it is not in the middle: %+v", p)
				}
				if head.Y+head.H > body.Y+0.1 {
					t.Errorf("the content %+v is not under the title %+v", body, head)
				}
				sheet := tc.form == env.FormPhone && !alert
				if sheet {
					end := float32(tc.h)
					if tc.foot > 120 {
						end -= tc.foot
					}
					if !about(p.Y+p.H, end) {
						t.Errorf("the sheet ends at %v, want %v", p.Y+p.H, end)
					}
				}
				if tc.besideOK && !alert {
					if yes.Y > body.Y || no.X < head.X+head.W || !about(no.Y, yes.Y) || yes.X < no.X+no.W {
						t.Errorf("取消 %+v and %+v are not beside the title %+v", no, yes, head)
					}
					return
				}
				if low := alert && tc.besideOK; low { // its text scrolls
				} else if top := min(no.Y, yes.Y); top < body.Y+body.H+17 || top > body.Y+body.H+19.5 {
					t.Errorf("the buttons begin %v under the content, want 18", top-body.Y-body.H)
				}
				// What is free under them.
				free := p.Y + p.H - max(no.Y+no.H, yes.Y+yes.H)
				want := float32(20)
				switch {
				case tc.form == env.FormDesktop:
					want = 22
				case sheet && tc.foot > 120:
					want = 16
				case sheet:
					want = max(16, tc.foot)
				}
				if free < want-0.5 || free > want+1.5 {
					t.Errorf("%v is free under the buttons, want %v", free, want)
				}
				switch {
				case tc.stack:
					if yes.Y+yes.H+8 > no.Y+0.1 || !about(yes.W, no.W) || yes.W < width-46 || yes.H < 55.9 || no.H < 55.9 {
						t.Errorf("%+v is not above 取消 %+v, both of the whole width and 56 high", yes, no)
					}
				case tc.even:
					if no.X+no.W+8 > yes.X+0.1 || !about(no.W, yes.W) || !about(no.W+yes.W+8, width-40-(p.W-width)) && !about(no.W+yes.W+8, width-42) {
						t.Errorf("取消 %+v and %+v are not as wide as one another", no, yes)
					}
				default:
					if no.X+no.W+8 > yes.X+0.1 || yes.X+yes.W < p.X+p.W-24 || no.X < p.X+60 {
						t.Errorf("取消 %+v and %+v are not at the right", no, yes)
					}
				}
				if high := min(no.H, yes.H); tc.form != env.FormDesktop && high < env.TouchSize-0.1 {
					t.Errorf("a button is %v high", high)
				}
			})
		}
	}
}

// TestDialogKeepsItsWidth: a form is as wide in a large window as in a small
// one, and never wider than the window.
func TestDialogKeepsItsWidth(t *testing.T) {
	for _, tc := range []struct {
		window       int
		width, wants float32
	}{{1000, 0, 460}, {2400, 0, 460}, {2400, 680, 680}, {500, 680, 460}} {
		d := newDialogTest(env.FormDesktop, tc.window, 800, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			env.Dialog(c, open, env.DialogOptions{Title: "标题", Width: tc.width, OK: &env.Btn{Label: "好"}}, func() {
				env.Input(c, new(string), "").Label("名称")
			}, nil)
		})
		if p := d.at(t, ui.RoleDialog, "标题"); !about(p.W, tc.wants) {
			t.Errorf("window %d, width %v: %v wide, want %v", tc.window, tc.width, p.W, tc.wants)
		}
	}
}

// TestDiscardOnlyWhenChanged: what closes a dialog but 取消 asks first where
// there are changes, and only there; the answer that loses nothing has the
// focus.
func TestDiscardOnlyWhenChanged(t *testing.T) {
	ways := map[string]func(d *dialogTest, p ui.Rect){
		"outside": func(d *dialogTest, p ui.Rect) { d.ClickAt(p.X+p.W/2, p.Y/2) },
		"Escape":  func(d *dialogTest, _ ui.Rect) { d.Key(0, ui.KeyEscape) }, // Android's back too
		"pull": func(d *dialogTest, p ui.Rect) {
			x, y := p.X+p.W/2, p.Y+12
			d.FingerDown(x, y)
			for i := range 10 {
				d.Advance(40 * time.Millisecond)
				d.FingerMove(x, y+15*float32(i+1))
			}
			d.Advance(200 * time.Millisecond)
			d.FingerUp(x, y+150)
		},
	}
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for name, way := range ways {
			if name == "pull" && form != env.FormPhone {
				continue
			}
			for _, changed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%v/%s/changed %v", form, name, changed), func(t *testing.T) {
					w, h := 1000, 800
					if form == env.FormPhone {
						w, h = sheetW, sheetH
					}
					text := "a"
					d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
						env.Dialog(c, open, env.DialogOptions{Title: "表单", Unsaved: changed, OK: &env.Btn{Label: "保存"}}, func() {
							env.Input(c, &text, "").Label("名称")
						}, nil)
					})
					at := d.at(t, ui.RoleDialog, "表单")
					way(d, at)
					d.settle()
					if !changed {
						if d.open || d.HasText("放弃修改？") {
							t.Fatalf("open %v: %q", d.open, d.Texts())
						}
						return
					}
					if !d.open || !d.HasText("放弃修改？") {
						t.Fatalf("does not ask: open %v, %q", d.open, d.Texts())
					}
					if !d.focused(ui.RoleButton, "继续编辑") {
						t.Error("继续编辑 does not have the focus")
					}
					d.click(t, "继续编辑")
					if !d.open || d.HasText("放弃修改？") || text != "a" || !near(d.at(t, ui.RoleDialog, "表单"), at) {
						t.Fatalf("继续编辑: open %v, %q", d.open, d.Texts())
					}
					way(d, at)
					d.settle()
					d.click(t, "放弃")
					if d.open || d.HasText("放弃修改？") {
						t.Fatalf("放弃: open %v, %q", d.open, d.Texts())
					}
					// 取消 never asks.
					d.open = true
					d.settle()
					d.click(t, "取消")
					if d.open || d.HasText("放弃修改？") {
						t.Fatalf("取消: open %v, %q", d.open, d.Texts())
					}
				})
			}
		}
	}
}

// TestDialogBusyAndFail: while it works a dialog says so in its button, takes
// nothing else and stays; after a failure it holds what it held, says why above
// the buttons, and works again.
func TestDialogBusyAndFail(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			w, h := 1000, 800
			if form == env.FormPhone {
				w, h = sheetW, sheetH
			}
			text, fail, busy, runs, backs := "https://a", "", false, 0, 0
			d := newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				env.Dialog(c, open, env.DialogOptions{Title: "导入", Unsaved: true, Layer: 1, Back: func() { backs++ },
					OK: &env.Btn{Label: "开始", Busy: busy, OnClick: func() { runs++; busy, fail = true, "" }}, Working: "正在导入…", Err: fail,
				}, func() {
					env.Input(c, &text, "").Label("链接")
				}, nil)
			})
			at := d.at(t, ui.RoleDialog, "导入")
			d.click(t, "开始")
			if runs != 1 || !d.HasText("正在导入…") || d.HasText("开始") {
				t.Fatalf("%d runs: %q", runs, d.Texts())
			}
			// Nothing closes it, or starts it again.
			d.Key(0, ui.KeyEscape)
			d.settle()
			d.ClickAt(at.X+at.W/2, at.Y/2)
			d.settle()
			for _, b := range []string{"取消", "返回", "正在导入…"} {
				r := d.at(t, ui.RoleButton, b)
				d.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				d.settle()
			}
			d.Key(ui.Cmd, ui.KeyEnter)
			d.settle()
			if form == env.FormPhone {
				y := at.Y + 12
				d.FingerDown(at.X+at.W/2, y)
				d.FingerMove(at.X+at.W/2, y+60)
				d.Frame()
				if now := d.at(t, ui.RoleDialog, "导入"); !near(now, at) {
					t.Errorf("it follows a finger: %+v, was %+v", now, at)
				}
				d.FingerMove(at.X+at.W/2, y+200)
				d.FingerUp(at.X+at.W/2, y+200)
				d.settle()
			}
			in := d.at(t, ui.RoleTextField, "链接")
			d.ClickAt(in.X+in.W/2, in.Y+in.H/2)
			d.Type("x")
			d.settle()
			if !d.open || d.HasText("放弃修改？") || runs != 1 || backs != 0 || text != "https://a" {
				t.Fatalf("busy: open %v, %d runs, %d back, %q: %q", d.open, runs, backs, text, d.Texts())
			}
			busy, fail = false, "下载失败：HTTP 403。检查链接后重试"
			d.settle()
			why, ok := d.Find(fail)
			field, yes, no := d.at(t, ui.RoleTextField, "链接"), d.at(t, ui.RoleButton, "开始"), d.at(t, ui.RoleButton, "取消")
			if !ok || why.Y < field.Y+field.H || why.Y+why.H > min(yes.Y, no.Y) {
				t.Errorf("the reason at %+v (%v) is not between the field %+v and the button %+v", why, ok, field, yes)
			}
			if text != "https://a" {
				t.Errorf("the field holds %q", text)
			}
			d.click(t, "开始")
			if runs != 2 || d.HasText("下载失败：HTTP 403。检查链接后重试") {
				t.Errorf("again: %d runs, %q", runs, d.Texts())
			}
		})
	}
	t.Run("a long reason", func(t *testing.T) {
		d := newDialogTest(env.FormPhone, 360, 640, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			env.Dialog(c, open, env.DialogOptions{Title: "导入", OK: &env.Btn{Label: "开始"}, Err: strings.Repeat("服务器返回了很长的一段内容。", 80)}, func() {
				env.Input(c, new(string), "").Label("链接")
			}, nil)
		})
		p, field, yes := d.at(t, ui.RoleDialog, "导入"), d.at(t, ui.RoleTextField, "链接"), d.at(t, ui.RoleButton, "开始")
		if yes.Y+yes.H > 640 || p.Y < 0 || field.Y < p.Y || field.H < 40 {
			t.Errorf("dialog %+v, field %+v, button %+v", p, field, yes)
		}
	})
}

// TestDangerFocus: what cannot be undone is not a stray Enter away: 取消 has
// the focus, and Enter does nothing else, wherever the focus is.
func TestDangerFocus(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		runs := 0
		d := newDialogTest(form, sheetW*2, sheetH, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
			if env.Alert(c, open, env.AlertOptions{Title: "移除根证书？", Body: "无法撤销。", OK: "移除", Danger: true}) {
				runs++
			}
		})
		if !d.focused(ui.RoleButton, "取消") {
			t.Errorf("form %v: 取消 does not have the focus", form)
		}
		// A press on the text takes the focus from it.
		body, _ := d.Find("无法撤销。")
		d.ClickAt(body.X+2, body.Y+2)
		d.settle()
		if d.focused(ui.RoleButton, "移除") {
			t.Errorf("form %v: 移除 has the focus", form)
		}
		d.Key(0, ui.KeyEnter)
		d.settle()
		d.Key(ui.Cmd, ui.KeyEnter)
		d.settle()
		if runs != 0 {
			t.Errorf("form %v: Enter runs it", form)
		}
		d.open = true
		d.settle()
		d.click(t, "移除")
		if runs != 1 || d.open {
			t.Errorf("form %v: 移除: %d runs, open %v", form, runs, d.open)
		}
	}
}

// TestDialogOpensWithoutKeyboard: a form's first field has the focus, but on a
// phone only where it is the only one: the keyboard would hide the rest.
func TestDialogOpensWithoutKeyboard(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for fields := range 3 {
			for _, asks := range []bool{false, true} { // the page has its first take the focus
				d := newDialogTest(form, sheetW, sheetH, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
					env.Dialog(c, open, env.DialogOptions{Title: "表单", Copy: func() string { return "" }, OK: &env.Btn{Label: "保存"}}, func() {
						env.Text(c, env.TextBody, "说明")
						for i := range fields {
							in := env.Input(c.Key(i), new(string), "").Label(fmt.Sprint("字段", i))
							if asks && i == 0 {
								in.AutoFocus()
							}
						}
					}, nil)
				})
				up, _ := d.TextInputActive()
				if want := fields == 1 || fields > 1 && form != env.FormPhone; up != want {
					t.Errorf("form %v, %d fields, asked %v: the keyboard is up: %v", form, fields, asks, up)
				}
				if up && !d.focused(ui.RoleTextField, "字段0") {
					t.Errorf("form %v, %d fields: the first does not have the focus", form, fields)
				}
			}
		}
	}
}

// TestDialogKeys: ⌘/Ctrl+Enter is OK wherever the focus is, and Enter in a
// field of one line where the dialog says so; the button's own refusal holds.
func TestDialogKeys(t *testing.T) {
	for _, tc := range []struct {
		name   string
		enter  bool // DialogOptions.Enter
		off    bool // OK is disabled
		field  string
		mods   ui.Modifiers
		submit bool
	}{
		{"Enter", true, false, "名称", 0, true},
		{"Enter, the page's own", false, false, "名称", 0, false},
		{"Enter, not ready", true, true, "名称", 0, false},
		{"Enter among lines", true, false, "备注", 0, false},
		{"⌘Enter", false, false, "名称", ui.Cmd, true},
		{"⌘Enter among lines", false, false, "备注", ui.Cmd, true},
		{"⌘Enter, not ready", false, true, "名称", ui.Cmd, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name, note, got := "", "", []string(nil)
			d := newDialogTest(env.FormDesktop, 1000, 800, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				now := name + note
				env.Dialog(c, open, env.DialogOptions{Title: "表单", Enter: tc.enter,
					OK: &env.Btn{Label: "保存", Disabled: tc.off, OnClick: func() { got = append(got, now) }}}, func() {
					env.Input(c, &name, "").Label("名称")
					env.TextArea(c, &note, false, "").Label("备注").Lines(3, 3)
				}, nil)
			})
			in := d.at(t, ui.RoleTextField, tc.field)
			d.ClickAt(in.X+in.W/2, in.Y+in.H/2)
			d.Type("ab")
			d.Key(tc.mods, ui.KeyEnter)
			d.settle()
			if tc.submit != (len(got) == 1 && got[0] == "ab") || len(got) > 1 {
				t.Errorf("submitted %q", got)
			}
		})
	}
}

// TestDialogHead: a dialog with nothing to answer has a × that closes it and
// has the focus, one with buttons has none; what is copied is ticked for a
// moment; a phone cannot enlarge.
func TestDialogHead(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		w, h := 1000, 800
		if form == env.FormPhone {
			w, h = sheetW, sheetH
		}
		big, form := false, form
		view := func(ok *env.Btn, footer func()) *dialogTest {
			return newDialogTest(form, w, h, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				env.Dialog(c, open, env.DialogOptions{Title: "查看配置", Sub: "我的机场", Width: env.DialogWideWidth, OK: ok, Expanded: &big,
					Copy: func() string { return "全文" }}, func() { env.LongText(c, "全文", true) }, footer)
			})
		}
		d := view(nil, nil)
		if !d.focused(ui.RoleButton, "关闭") {
			t.Errorf("form %v: × does not have the focus", form)
		}
		p, x, copied := d.at(t, ui.RoleDialog, "查看配置"), d.at(t, ui.RoleButton, "关闭"), d.at(t, ui.RoleButton, "复制")
		size := float32(env.TouchSize)
		if form == env.FormDesktop {
			size = 32
		}
		if x.W != size || x.H != size || x.X+x.W > p.X+p.W-13 || x.X+x.W < p.X+p.W-16 || copied.X+copied.W > x.X {
			t.Errorf("form %v: × at %+v in %+v, 复制 at %+v", form, x, p, copied)
		}
		if form == env.FormPhone {
			for _, foot := range []float32{0, 34, 336} {
				d.SetInsets(47, 0, foot, 0)
				d.settle()
				if box := d.at(t, ui.RoleScroll, ""); box.Y+box.H > sheetH-max(foot, 16)+0.1 {
					t.Errorf("with %v at the end of the screen the text's box is at %+v", foot, box)
				}
			}
			d.SetInsets(0, 0, 0, 0)
			d.settle()
		}
		title, sub := d.at(t, ui.RoleHeading, "查看配置"), ui.Rect{}
		if r, ok := d.Find("我的机场"); ok {
			sub = r
		}
		if sub.Y < title.Y+title.H-0.1 || sub.X != title.X {
			t.Errorf("form %v: 我的机场 at %+v, the title at %+v", form, sub, title)
		}
		d.click(t, "复制")
		if d.Clipboard() != "全文" {
			t.Errorf("form %v: copied %q", form, d.Clipboard())
		}
		before := d.fullImage()
		d.Advance(2 * time.Second)
		d.Frame()
		if same(before, d.fullImage(), copied) {
			t.Errorf("form %v: no tick, or one that stays", form)
		}
		_, can := d.AccessByRole(ui.RoleButton, "放大窗口")
		if can != (form != env.FormPhone) {
			t.Errorf("form %v: 放大: %v", form, can)
		}
		if can {
			d.click(t, "放大窗口")
			if now := d.at(t, ui.RoleDialog, "查看配置"); !about(now.W, float32(w)-40) || !about(now.H, float32(h)-40) {
				t.Errorf("form %v: enlarged it is %+v", form, now)
			}
			d.click(t, "还原大小")
		}
		d.click(t, "关闭")
		if d.open {
			t.Errorf("form %v: × does not close it", form)
		}
		for name, d := range map[string]*dialogTest{"OK": view(&env.Btn{Label: "保存"}, nil), "footer": view(nil, func() {})} {
			if _, ok := d.AccessByRole(ui.RoleButton, "关闭"); ok {
				t.Errorf("form %v: a dialog with buttons (%s) has a ×", form, name)
			}
		}
	}
}

// same reports whether two pictures are the same within r.
func same(a, b *image.RGBA, r ui.Rect) bool {
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return false
			}
		}
	}
	return true
}

// TestDialogLines: a line parts the title from what is scrolled behind it, and
// one the buttons, where there is more.
func TestDialogLines(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		for _, rows := range []int{1, 60} {
			var k env.TokenSet
			d := newDialogTest(form, sheetW, sheetH, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				k = *env.Tokens(c)
				env.Dialog(c, open, env.DialogOptions{Title: "长表单", OK: &env.Btn{Label: "保存"}}, func() {
					for i := range rows {
						env.Text(c, env.TextBody, fmt.Sprint("行", i))
					}
				}, nil)
			})
			p, title, yes := d.at(t, ui.RoleDialog, "长表单"), d.at(t, ui.RoleHeading, "长表单"), d.at(t, ui.RoleButton, "保存")
			lines := func() (top, bottom bool) {
				img, x := d.fullImage(), int(p.X+8) // beside all content
				find := func(from, to float32) bool {
					for y := int(from); y < int(to); y++ {
						if c := img.RGBAAt(x, y); (ui.Color{R: c.R, G: c.G, B: c.B, A: c.A}) == k.FloatHair {
							return true
						}
					}
					return false
				}
				return find(title.Y+title.H, title.Y+title.H+16), find(yes.Y-20, yes.Y)
			}
			more := rows > 1
			if top, bottom := lines(); top || bottom != more {
				t.Errorf("form %v, %d rows, at the start: lines %v, %v", form, rows, top, bottom)
			}
			d.Scroll(p.X+p.W/2, p.Y+p.H/2, 0, 100)
			d.settle()
			if top, bottom := lines(); top != more || bottom != more {
				t.Errorf("form %v, %d rows, on the way: lines %v, %v", form, rows, top, bottom)
			}
			d.Scroll(p.X+p.W/2, p.Y+p.H/2, 0, 9000)
			d.settle()
			if top, bottom := lines(); top != more || bottom {
				t.Errorf("form %v, %d rows, at the end: lines %v, %v", form, rows, top, bottom)
			}
		}
	}
}

// TestDialogLayers: another layer's content comes in from the right, and goes
// back from the left, while the dialog changes its height; the arrow, Escape
// and Android's back go one layer back, and ask where that loses something; a
// press outside closes all of it.
func TestDialogLayers(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			layer, changed, loses := 0, false, false
			d := newDialogTest(form, sheetW*2-20, sheetH, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				o := env.DialogOptions{Title: "链式代理", OK: &env.Btn{Label: "保存"}, Unsaved: changed, Layer: layer, BackLoses: loses}
				if layer > 0 {
					o.Title, o.Back = "编辑链路", func() { layer = 0 }
				}
				env.Dialog(c, open, o, func() {
					for i := range 3 + 5*layer {
						env.Text(c, env.TextBody, fmt.Sprintf("%d-%d", layer, i))
					}
				}, nil)
			})
			place := func(text string) ui.Rect { r, _ := d.Find(text); return r }
			rest, low := place("0-0").X, d.at(t, ui.RoleDialog, "链式代理").H
			layer = 1
			d.Frame()
			d.Advance(40 * time.Millisecond)
			from, mid := place("1-0").X, d.at(t, ui.RoleDialog, "编辑链路").H
			if from <= rest+2 || from > rest+40 {
				t.Errorf("the next layer comes in at %v, to %v", from, rest)
			}
			d.settle()
			high := d.at(t, ui.RoleDialog, "编辑链路").H
			if place("1-0").X != rest || high < low+50 {
				t.Errorf("it is at %v, want %v; %v high, was %v", place("1-0").X, rest, high, low)
			}
			if mid <= low || mid >= high {
				t.Errorf("the height jumps from %v by %v to %v", low, mid, high)
			}
			d.Key(0, ui.KeyEscape)
			d.Frame()
			d.Advance(40 * time.Millisecond)
			if layer != 0 || !d.open {
				t.Fatalf("Escape: layer %d, open %v", layer, d.open)
			}
			if x := place("0-0").X; x >= rest-2 || x < rest-40 {
				t.Errorf("the layer before comes back at %v, to %v", x, rest)
			}
			d.settle()
			layer = 1
			d.settle()
			d.click(t, "返回")
			if layer != 0 || !d.open {
				t.Fatalf("the arrow: layer %d, open %v", layer, d.open)
			}
			if _, ok := d.AccessByRole(ui.RoleButton, "返回"); ok {
				t.Error("the first layer has an arrow")
			}
			// Changes that going back keeps, and those it loses.
			layer, changed = 1, true
			d.settle()
			d.click(t, "返回")
			if layer != 0 || d.HasText("放弃修改？") {
				t.Errorf("it asks where nothing is lost: layer %d, %q", layer, d.Texts())
			}
			layer, loses = 1, true
			d.Move(5, 5) // else Escape closes the arrow's tip
			d.settle()
			d.Key(0, ui.KeyEscape)
			d.settle()
			if layer != 1 || !d.HasText("放弃修改？") {
				t.Fatalf("it does not ask: layer %d, %q", layer, d.Texts())
			}
			d.click(t, "放弃")
			if layer != 0 || !d.open {
				t.Errorf("放弃: layer %d, open %v", layer, d.open)
			}
			layer, changed, loses = 1, false, false
			d.settle()
			d.ClickAt(5, 5)
			d.settle()
			if d.open {
				t.Error("a press outside does not close it all")
			}
		})
	}
}

// TestOneScrim: a question over a dialog darkens the dialog, and the page no
// more than the dialog did.
func TestOneScrim(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		for _, dark := range []bool{false, true} {
			d := newDialogTest(form, sheetW, sheetH, ui.TesterOptions{Dark: dark}, func(c *ui.Context, open *bool) {
				env.Dialog(c, open, env.DialogOptions{Title: "表单", Unsaved: true, OK: &env.Btn{Label: "保存"}}, func() {
					ui.Box(c).Height(500)
				}, nil)
			})
			p := d.at(t, ui.RoleDialog, "表单")
			look := func() (page, panel color.RGBA) {
				img := d.fullImage()
				return img.RGBAAt(4, 4), img.RGBAAt(int(p.X+p.W/2), int(p.Y+p.H-8))
			}
			page, panel := look()
			d.Key(0, ui.KeyEscape)
			d.settle()
			if !d.HasText("放弃修改？") {
				t.Fatalf("no question: %q", d.Texts())
			}
			if now, under := look(); now != page || under == panel {
				t.Errorf("form %v dark %v: the page is %v, was %v; the dialog %v, was %v", form, dark, now, page, under, panel)
			}
			d.click(t, "继续编辑")
			if now, over := look(); now != page || over != panel {
				t.Errorf("form %v dark %v, after it: the page is %v, was %v; the dialog %v, was %v", form, dark, now, page, over, panel)
			}
		}
	}
}

// TestDialogOpensPastTitleButtons: a dialog without a field opens with the focus
// on the first thing in its content that takes it, or on 取消, and not on 复制, ⋯
// or 放大 beside its title; one with a field has it there, and one to look at on
// its ×. So does the layer one goes back to. Escape closes it at once.
func TestDialogOpensPastTitleButtons(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		for _, tc := range []struct {
			name string
			look bool // no buttons
			body func(c *ui.Context)
			role ui.Role
			want string
		}{
			{"a row", false, func(c *ui.Context) {
				on := false
				env.RowGroup(c, func() {
					env.RowSwitch(c, "不能用", "", &on).Disabled(true)
					env.RowSwitch(c, "第一行", "", &on)
					env.RowAction(c, env.Btn{Label: "第二行"})
				})
			}, ui.RoleSwitch, "第一行"},
			{"text alone", false, func(c *ui.Context) { ui.Text(c, "没有内容") }, ui.RoleButton, "取消"},
			{"a field after a row", false, func(c *ui.Context) {
				on, text := false, ""
				env.RowGroup(c, func() {
					env.RowSwitch(c, "第一行", "", &on)
					env.RowInput(c, &text, env.RowInputOptions{Label: "名称"})
				})
			}, ui.RoleTextField, "名称"},
			{"to look at", true, func(c *ui.Context) {
				env.RowGroup(c, func() { env.RowAction(c, env.Btn{Label: "刷新"}) })
			}, ui.RoleButton, "关闭"},
		} {
			big, layer := false, 0
			d := newDialogTest(form, 1100, 800, ui.TesterOptions{}, func(c *ui.Context, open *bool) {
				o := env.DialogOptions{Title: "标题", Layer: layer, Expanded: &big, Copy: func() string { return "" },
					Menu: func(_ *ui.Context, m *ui.Menu) { env.Item(m, "导入") }}
				if !tc.look {
					o.OK = &env.Btn{Label: "保存"}
				}
				body := tc.body
				if layer == 1 {
					o.Back = func() { layer = 0 }
					body = func(c *ui.Context) { ui.Text(c, "下一层") }
				}
				env.Dialog(c, open, o, func() { body(c) }, nil)
			})
			if !d.focused(tc.role, tc.want) {
				t.Errorf("form %v, %s: the focus is not on %q", form, tc.name, tc.want)
			}
			layer = 1
			d.settle()
			layer = 0
			d.settle()
			for _, name := range []string{"复制", "更多", "放大窗口"} {
				if b, ok := d.AccessByRole(ui.RoleButton, name); ok && (b.Focused || b.Disabled) {
					t.Errorf("form %v, %s: back on the first layer, %q: %+v", form, tc.name, name, b)
				}
			}
			d.Key(0, ui.KeyEscape)
			d.settle()
			if d.open || big {
				t.Errorf("form %v, %s: after Escape: open %v, enlarged %v", form, tc.name, d.open, big)
			}
		}
	}
}
