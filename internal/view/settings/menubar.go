package settings

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/trayart"
)

// menuBarPreview caches the rendered icon of the 菜单栏 preview.
type menuBarPreview struct {
	mu  sync.Mutex
	key string
	src ui.ImageSource
	w   float32

	// The menu bar's own appearance, as menuBarDark answered last. UI thread
	// only.
	dark, known bool
	asking      bool
	asked       time.Time
	askedIn     bool // the window's appearance then
}

// menuBarDark asks the tray whether the menu bar is dark. It may wait for
// another process or the main thread.
var menuBarDark func() (dark, known bool)

// SetMenuBarDark sets what the preview asks for the menu bar's appearance: the
// tray, which the window process does not have itself.
func SetMenuBarDark(fn func() (dark, known bool)) { menuBarDark = fn }

// barDark is the menu bar's appearance, which follows neither the app's nor
// always the system's; the window's until the tray has answered. While the
// preview is drawn it asks again now and then.
func (p *Page) barDark(window bool) bool {
	m := &p.menuBar
	if ask := menuBarDark; ask != nil && !m.asking && (window != m.askedIn || time.Since(m.asked) >= 2*time.Second) {
		m.asking, m.asked, m.askedIn = true, time.Now(), window
		var dark, known bool
		p.e.Then(func() error {
			dark, known = ask()
			return nil
		}, func(error) { m.dark, m.known, m.asking = dark, known, false })
	}
	if m.known {
		return m.dark
	}
	return window
}

// menuBarSection is 菜单栏 (macOS, docs/design.md §7): what shows beside
// the icon, with a preview drawn like the real thing.
func (p *Page) menuBarSection(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	e.Kit.Section(c, i18n.T("菜单栏显示"), "", func() {
		p.menuBarPreview(c, t, s)
		speedOpts := []string{i18n.T("上下行"), i18n.T("仅下行"), i18n.T("不显示")}
		speedVals := []string{model.TraySpeedBoth, model.TraySpeedDown, model.TraySpeedOff}
		p.selectRow(c, i18n.T("实时速度"), "", mapName(s.TraySpeed, speedVals, speedOpts), speedOpts, func(v string) {
			s.TraySpeed = mapValue(v, speedOpts, speedVals)
			s.HideTraySpeed = s.TraySpeed == model.TraySpeedOff
			p.save(s, "", nil)
		})
		p.switchRow(c, i18n.T("流量图"), i18n.T("最近 8 秒的流量"), s.TrayGraph, func(on bool) { s.TrayGraph = on; p.save(s, "", nil) })
		p.switchRow(c, i18n.T("当前节点"), i18n.T("主代理组的节点"), s.TrayNode, func(on bool) { s.TrayNode = on; p.save(s, "", nil) })
		p.switchRow(c, i18n.T("代理模式"), i18n.T("处于全局或直连模式时显示"), s.TrayMode, func(on bool) { s.TrayMode = on; p.save(s, "", nil) })
	})
}

// menuBarPreview draws the icon and the text as the menu bar would, from
// the current state (sample traffic when the core is stopped).
func (p *Page) menuBarPreview(c *ui.Context, t *ui.Theme, s model.Settings) {
	api := p.e.API
	st := api.Status()
	if st.Core != model.CoreRunning {
		st = model.Status{Core: model.CoreRunning, SystemProxy: true, Mode: model.ModeGlobal, Up: 24 << 10, Down: 1300 << 10}
	}
	if st.Mode == model.ModeRule && s.TrayMode {
		st.Mode = model.ModeGlobal // show what the option adds
	}
	node := ""
	if s.TrayNode {
		node = i18n.T("香港 01")
		px := api.Proxies()
		for _, g := range px.Groups {
			if g.Name == px.MainGroup && g.Now != "" {
				node = g.Now
			}
		}
	}
	look := trayart.Look{
		State:      trayart.StateOf(st),
		TUN:        st.Core == model.CoreRunning && st.TUN,
		Capture:    api.CaptureStatus().Enabled,
		SpeedLines: trayart.SpeedLinesFor(st, s),
	}
	if s.TrayGraph {
		up, down := api.TrafficHistory()
		look.Graph = trayart.Graph(up, down)
		idle := true
		for _, v := range look.Graph {
			idle = idle && v == 0
		}
		if idle { // a sample shape, so the option shows
			look.Graph = []float64{0.2, 0.35, 0.7, 0.9, 0.5, 0.3, 1, 0.6}
		}
	}
	title := trayart.TitleForBar(st, node, s, true)
	dark := p.barDark(t.Dark)
	src, w := p.menuBar.icon(look, dark)

	bar := ui.RGB(236, 236, 236) // design-ok: 预览系统菜单栏的固定配色
	ink := ui.RGB(0, 0, 0)       // design-ok: 预览系统菜单栏的固定配色
	if dark {
		bar, ink = ui.RGB(40, 40, 42), ui.RGB(255, 255, 255) // design-ok: 预览系统菜单栏的固定配色
	}
	z := env.Sizes(c)
	ui.Row(c).Padding(12, 16, 12, 20).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(4, 10).Radius(z.FieldRadius).Background(bar).Children(func() {
			if src != nil {
				ui.Image(c, src).Width(w).Height(18)
			}
			if title != "" {
				env.Num(c, env.TextBody, title).TextColor(ink).SingleLine()
			}
		})
	})
}

func (m *menuBarPreview) icon(l trayart.Look, dark bool) (ui.ImageSource, float32) {
	key := l.Key()
	if dark {
		key += "|dark"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if key == m.key {
		return m.src, m.w
	}
	img := trayart.Render(l, trayart.Ink{Dark: dark})
	m.key, m.src, m.w = key, ui.NewBitmap(img), float32(img.Bounds().Dx())/2
	return m.src, m.w
}
