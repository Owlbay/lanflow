package settings

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/applogo"
	"lanflow/internal/view/env"
)

// 设置 › 主题配置: light and dark, the accent, the size and the font of the
// text, and on a computer the look of the app's icon. All but the appearance
// are this device's own (model.UIState.Theme).

// themeUI is the state of 主题配置.
type themeUI struct {
	custom  bool    // 自定义 is chosen, whatever the scale
	scale   float64 // of the slider, in percent
	sliding bool    // it was moved and is not applied yet
	fonts   fontDialog
}

// fontDialog is the list of fonts to choose from.
type fontDialog struct {
	open    bool
	loading bool
	loaded  bool
	query   string
	names   []string
	list    ui.ListState
}

// scaleStep is a step of the slider, in percent.
const scaleStep = 10

// The accents and the looks of the icon by name, in the order of env.Accents
// and applogo.Looks.
var (
	accentNames = map[string]string{"": "蓝色", "sky": "天蓝", "teal": "青色", "indigo": "靛蓝", "purple": "紫色", "plum": "梅紫"}
	logoNames   = map[string]string{applogo.Auto: "默认", "light": "浅色", "dark": "深色", "blue": "蓝色", "teal": "青色", "purple": "紫色", "red": "红色", "orange": "橙色"}
)

// themeTab is 主题配置.
func (p *Page) themeTab(c *ui.Context) {
	e := p.e
	e.Kit.Section(c, "", "", func() {
		p.appearanceRow(c)
		p.accentRow(c)
	})
	e.Kit.Section(c, i18n.T("文字"), "", func() {
		p.textScaleRows(c)
		p.fontRow(c)
	})
	if !e.Mobile { // the launcher's icon cannot be changed there
		e.Kit.Section(c, "", "", func() { p.logoRow(c) })
	}
}

// saveTheme stores a change of the theme.
func (p *Page) saveTheme(key string, change func(t *model.Theme)) {
	p.e.SaveUIState("theme-"+key, func(u *model.UIState) { change(&u.Theme) })
}

// wideRow is a row whose control needs a phone's whole width.
func (p *Page) wideRow(c *ui.Context, label string, control func()) {
	if env.PhoneUI && p.e.Phone {
		stackedRow(c, nil, label, "", control)
		return
	}
	p.e.Kit.Row(c, label, "", control)
}

// appearanceRow is 外观: as the system, light or dark.
func (p *Page) appearanceRow(c *ui.Context) {
	opts, vals := []string{i18n.T("跟随系统"), i18n.T("浅色"), i18n.T("深色")}, []string{"system", "light", "dark"}
	look := 0
	for i, v := range vals {
		if v == p.e.AppearanceShown() {
			look = i
		}
	}
	picked := -1
	label := i18n.T("外观")
	var seg ui.Element
	p.wideRow(c, label, func() {
		seg = env.Segment(c, opts, look, func(i int) { picked = i }).Label(label)
		if env.PhoneUI && p.e.Phone { // as wide as the card
			seg.FillWidth()
		}
	})
	if key := env.ByKey(seg); picked >= 0 {
		p.e.ChangeLook(c, env.LookFrom{On: seg.Bounds(), Key: key}, vals[picked])
	}
}

// choice is one of several to look at, side by side: draw draws it, side wide,
// and the chosen one has a ring. It reports that another is chosen.
func choice(c *ui.Context, key, name string, side, radius float32, on bool, draw func()) (el ui.Element, picked bool) {
	const gap = 4 // between it and its ring
	k := env.Tokens(c)
	el = ui.ButtonBase(c.Key(key)).Size(side+2*gap, side+2*gap).Shrink(0).Center().Radius(radius + gap).
		Role(ui.RoleRadio).Checked(on).Label(name).Tooltip(name).Cursor(ui.CursorPointer)
	if on {
		el.DrawOver(func(p *ui.Painter, r ui.Rect) { p.Stroke(r, k.Ring, min(radius+gap, r.H/2), k.RingWidth) })
	}
	el.Children(draw)
	return el, el.Clicked() && !on
}

// accentRow is 主题色. Its name stands beside the dots: color alone does not
// tell.
func (p *Page) accentRow(c *ui.Context) {
	label, shown := i18n.T("主题色"), env.LookOf(c).Accent
	p.wideRow(c, label, func() {
		side, touch := env.Sizes(c).IconInline+10, env.FormOf(c) != env.FormDesktop
		if touch {
			side = env.TouchSize - 8 // with the room for its ring, a finger's target
		}
		if !touch {
			env.Text(c, env.TextBody, i18n.T(accentNames[shown])).TextColor(env.Tokens(c).Muted)
		}
		ui.Row(c).Gap(2).Wrap().Role(ui.RoleRadioGroup).Label(label).FocusGroup(ui.Horizontal).Children(func() {
			for _, id := range env.Accents() {
				el, picked := choice(c, "accent:"+id, i18n.T(accentNames[id]), side, side/2, id == shown, func() {
					ui.Box(c).Size(side, side).Radius(env.RadiusFull).Background(env.AccentFill(c, id))
				})
				if key := env.ByKey(el); picked {
					p.e.ChangeAccent(c, env.LookFrom{On: el.Bounds(), Key: key}, id, func() {
						p.saveTheme("accent", func(t *model.Theme) { t.Accent = id })
					})
				}
			}
		})
	})
}

// textScaleRows are 文字大小: as the system, or the user's own with a slider.
// What is dragged shows in a sample and is applied once let go: the slider
// would move away under the pointer.
func (p *Page) textScaleRows(c *ui.Context) {
	u := &p.theme
	now := env.TextChosen()
	if now.Scale > 0 {
		u.custom = true
	}
	if !u.sliding {
		u.scale = math.Round(float64(env.TextScale(c)) * 100)
	}
	label, sel := i18n.T("文字大小"), 0
	if u.custom {
		sel = 1
	}
	p.wideRow(c, label, func() {
		seg := env.Segment(c, []string{i18n.T("跟随系统"), i18n.T("自定义")}, sel, func(i int) {
			u.custom, u.sliding = i == 1, false
			if i == 0 {
				p.setTextScale(0)
			} else {
				p.setTextScale(float32(snapScale(u.scale)) / 100) // what is shown now stays
			}
			c.Invalidate()
		}).Label(label)
		if env.PhoneUI && p.e.Phone {
			seg.FillWidth()
		}
	})
	if !u.custom {
		return
	}
	ui.Column(c.Key("scale")).Gap(8).Padding(12, 16, 12, 20).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			env.SampleText(c, env.TextBody, float32(u.scale/100), i18n.T("应用内的文字将以这个大小显示")).Grow(1).Shrink(1).Basis(0).MinWidth(0)
			env.Num(c, env.TextBodyStrong, strconv.Itoa(int(u.scale))+"%").Shrink(0)
		})
		s := env.Slider(c.Key("scale-slider"), &u.scale, env.MinTextScale*100, env.MaxTextScale*100, scaleStep, label).FillWidth()
		if s.Changed() {
			u.sliding = true
			c.Invalidate() // the sample is drawn already
		}
		if _, held := s.PressedButton(); u.sliding && !held {
			u.sliding = false
			p.setTextScale(float32(u.scale / 100))
			c.Invalidate()
		}
	})
}

// snapScale is the slider's step nearest to percent.
func snapScale(percent float64) float64 {
	v := math.Round(percent/scaleStep) * scaleStep
	return max(env.MinTextScale*100, min(v, env.MaxTextScale*100))
}

// setTextScale applies and stores the size of the text; 0 follows the system.
func (p *Page) setTextScale(scale float32) {
	t := env.TextChosen()
	t.Scale = scale
	env.SetText(t)
	p.saveTheme("scale", func(t *model.Theme) { t.TextScale = scale })
}

// setFont applies and stores the font; "" is the system's.
func (p *Page) setFont(name string) {
	t := env.TextChosen()
	t.Font = name
	env.SetText(t)
	p.saveTheme("font", func(t *model.Theme) { t.Font = name })
}

// androidFonts are the families every Android has: it does not list the ones
// installed.
var androidFonts = []string{"serif", "monospace"}

// fontName is what a font is called in the list.
func fontName(family string) string {
	switch family {
	case "":
		return i18n.T("系统默认")
	case "serif":
		return i18n.T("衬线")
	case "monospace":
		return i18n.T("等宽")
	}
	return family
}

// fontRow is 字体.
func (p *Page) fontRow(c *ui.Context) {
	label, font := i18n.T("字体"), env.TextChosen().Font
	if env.PhoneUI && env.Material() && p.e.Mobile {
		names := []string{fontName("")}
		for _, f := range androidFonts {
			names = append(names, fontName(f))
		}
		p.selectRow(c, label, "", fontName(font), names, func(v string) {
			for _, f := range append([]string{""}, androidFonts...) {
				if fontName(f) == v {
					p.setFont(f)
				}
			}
		})
		return
	}
	if env.PhoneUI && p.e.Phone {
		if p.navRow(c, label, "", fontName(font)) {
			p.openFonts()
		}
		return
	}
	p.e.Kit.Row(c, label, "", func() {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: fontName(font), Chevron: true, OnClick: p.openFonts}).Description(label)
	})
}

// openFonts opens the list of fonts; asking the system for them takes a while.
func (p *Page) openFonts() {
	f := &p.theme.fonts
	f.open, f.query = true, ""
	if f.loading || f.loaded {
		return
	}
	f.loading = true
	var names []string
	p.e.Then(func() error {
		for _, fam := range ui.FontFamilies() {
			names = append(names, fam.Name)
		}
		return nil
	}, func(error) { f.names, f.loading, f.loaded = names, false, true })
}

// fontsDialog is the list of fonts, each with a sample of itself.
func (p *Page) fontsDialog(c *ui.Context) {
	f := &p.theme.fonts
	k, z := env.Tokens(c), env.Sizes(c)
	env.Dialog(c.Key("fonts"), &f.open, env.DialogOptions{Title: i18n.T("字体"), Width: 420}, func() {
		env.SearchBox(c.Key("font-search"), &f.query, i18n.T("搜索字体")).FillWidth().Background(k.Track).NoShadow()
		if f.loading {
			ui.Row(c).Height(z.SettingRow).Center().Children(func() { env.Spinner(c, z.Icon, i18n.T("正在读取字体…")) })
			return
		}
		shown, now := []string{""}, env.TextChosen().Font
		if q := strings.ToLower(strings.TrimSpace(f.query)); q != "" {
			shown = nil
			for _, n := range f.names {
				if strings.Contains(strings.ToLower(n), q) {
					shown = append(shown, n)
				}
			}
		} else {
			shown = append(shown, f.names...)
		}
		if len(shown) == 0 {
			env.Text(c, env.TextBody, i18n.T("没有匹配的字体")).TextColor(k.Muted).TextAlign(ui.Center).Padding(24, 0)
			return
		}
		h := z.SettingRow * env.TextScale(c)
		f.list.RowHeight = h
		f.list.Key = func(i int) any { return shown[i] }
		list := ui.List(c.Key("font-list"), &f.list, len(shown), func(i int) {
			if p.fontChoice(c, shown[i], shown[i] == now, h) {
				f.open = false
				if shown[i] != now {
					p.setFont(shown[i])
				}
			}
		}).Height(h * float32(min(len(shown), 8))).Shrink(1).MinHeight(h).FillWidth().Background(k.Track).Label(i18n.T("字体"))
		env.Frame(c, list)
	}, nil)
}

// fontChoice is a font of the list; it reports a click.
func (p *Page) fontChoice(c *ui.Context, family string, on bool, h float32) bool {
	k, z := env.Tokens(c), env.Sizes(c)
	name := fontName(family)
	row := ui.ButtonBase(c.Key("font")).Row().FillWidth().Height(h).PaddingX(14).Gap(12).AlignItems(ui.Center).Justify(ui.Start).
		Label(name).Role(ui.RoleRadio).Checked(on).Cursor(ui.CursorPointer).FocusRingOffset(-2)
	hoverGround(c, row, 0)
	row.Children(func() {
		label := env.Text(c, env.TextBodyStrong, name).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		if env.TextScale(c) >= 1.5 { // the name has the room of the sample, too
			label.MaxLines(2)
		} else {
			label.SingleLine()
			env.Text(c, env.TextBody, i18n.T("字体 Aa 123")).Font(family).SingleLine().TextColor(k.Muted).Shrink(0).AccessHidden(true)
		}
		mark := ui.Box(c).Size(z.Icon, z.Icon).Shrink(0)
		if on {
			mark.TextColor(k.Accent).Children(func() { p.e.Kit.Icon(c, "check", z.Icon) })
		}
	})
	return row.Clicked()
}

// logoSide is a look of the icon in 应用图标.
const logoSide = 48

// logoRow is 应用图标.
func (p *Page) logoRow(c *ui.Context) {
	label := i18n.T("应用图标")
	note := i18n.T("窗口打开时用于任务栏和窗口标题")
	if p.e.Mac {
		note = i18n.T("窗口打开时用于 Dock 和应用切换器")
	}
	stackedRow(c, nil, label, note, func() {
		ui.Row(c).Gap(8).Wrap().Margin(0, -4).Role(ui.RoleRadioGroup).Label(label).FocusGroup(ui.Horizontal).Children(func() {
			for _, id := range applogo.Looks {
				name := i18n.T(logoNames[id])
				ui.Column(c.Key("logo:" + id)).Gap(2).AlignItems(ui.Center).MinWidth(logoSide + 12).Children(func() {
					_, picked := choice(c, "look", name, logoSide, env.Sizes(c).MenuRadius, id == applogo.Chosen(), func() {
						if img := applogo.Image(id, c.Theme().Dark); img != nil {
							ui.Image(c, img).Size(logoSide, logoSide)
						}
					})
					env.Text(c, env.TextCaption, name).TextColor(env.Tokens(c).Muted).AccessHidden(true)
					if picked {
						p.setLogo(id)
						c.Invalidate()
					}
				})
			}
		})
	})
}

// setLogo applies and stores the look of the icon.
func (p *Page) setLogo(id string) {
	if p.e.SetLogo != nil {
		p.e.SetLogo(id)
	} else {
		applogo.Set(id)
	}
	p.saveTheme("logo", func(t *model.Theme) { t.Logo = id })
}
