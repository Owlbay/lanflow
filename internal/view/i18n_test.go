package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// hasCJK reports whether s holds a Han character or CJK/fullwidth
// punctuation.
func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) {
			return true
		}
	}
	return false
}

// chineseChecker fails the test for any rendered text that still holds
// Chinese once the fake's data (names, places) is removed. In Japanese, Han
// and punctuation of its texts are none (japaneseHan).
type chineseChecker struct {
	t    *testing.T
	lang string
	data []string
	seen map[string]bool
}

// newChineseChecker checks a window in lang. data is let through, and so are the
// languages' names for themselves, as the language selector has them.
func newChineseChecker(t *testing.T, lang string, data ...string) *chineseChecker {
	for _, l := range i18n.Languages {
		data = append(data, i18n.Autonym(l))
	}
	return &chineseChecker{t: t, lang: lang, data: data, seen: map[string]bool{}}
}

func (c *chineseChecker) chinese(s string) bool {
	if c.lang != i18n.JA {
		return hasCJK(s)
	}
	own := japaneseHan(c.t)
	return slices.ContainsFunc(han.FindAllString(s, -1), func(h string) bool { return !own[h] })
}

func (c *chineseChecker) text(where, s string) {
	c.t.Helper()
	clean := s
	for _, d := range c.data {
		if d != "" {
			clean = strings.ReplaceAll(clean, d, "")
		}
	}
	if c.chinese(clean) && !c.seen[s] {
		c.seen[s] = true
		c.t.Errorf("%s: Chinese in %s: %q", where, c.lang, s)
	}
}

func (c *chineseChecker) frame(where string, tt *ui.Tester) {
	c.t.Helper()
	tt.Frame()
	for _, s := range tt.Texts() {
		c.text(where, s)
	}
}

func (c *chineseChecker) menu(where string, items []*mygo.MenuItem) {
	c.t.Helper()
	for _, it := range items {
		c.text(where, it.Label)
		c.text(where, it.Subtitle)
		c.menu(where, it.Submenu)
	}
}

// TestTranslatedUIHasNoChinese renders every page, the settings tabs and the
// dialogs the fake backend can show in each language but Chinese and fails on
// any Chinese left in the chrome (docs/design.md §5.8 语言). Names the fake
// fabricates (nodes, groups, subscriptions, places) are data and are ignored.
func TestTranslatedUIHasNoChinese(t *testing.T) {
	for _, lang := range translations {
		t.Run(lang, func(t *testing.T) { uiHasNoChinese(t, lang) })
	}
}

func uiHasNoChinese(t *testing.T, lang string) {
	i18n.SetLang(lang)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api, s, _ := newTest(t)
	tt := newSketchTester(t, s.View, 1180, 900)
	c := newChineseChecker(t, lang, api.DataStrings()...)
	tt.SetTitleBar(ui.TitleBar{Height: 52})

	// Pages, with the core running.
	for _, p := range env.Order {
		s.navigate(p, "")
		c.frame("page "+string(p), tt)
	}
	// Pages with the core stopped (empty states, banners, status bar).
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	for _, p := range env.Order {
		s.navigate(p, "")
		c.frame("page "+string(p)+" (core stopped)", tt)
	}
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	// Direct and global mode notes.
	for _, m := range []model.Mode{model.ModeDirect, model.ModeGlobal} {
		if err := api.SetMode(m); err != nil {
			t.Fatal(err)
		}
		for _, p := range []env.Page{env.Overview, env.Proxies, env.Net} {
			s.navigate(p, "")
			c.frame("page "+string(p)+" in "+string(m), tt)
		}
	}
	if err := api.SetMode(model.ModeRule); err != nil {
		t.Fatal(err)
	}
	// Toasts.
	s.ToggleSystemProxy()
	c.frame("system proxy toast", tt)
	s.ToggleSystemProxy()
	c.frame("system proxy toast", tt)

	// Settings tabs and the dialogs behind them.
	for _, tab := range []string{"general", "theme", "proxy", "dns", "sniffer", "override", "kernel", "sync", "about"} {
		s.navigate(env.Settings, tab)
		c.frame("settings "+tab, tt)
	}
	s.navigate(env.Settings, "override:global")
	c.frame("override editor", tt)
	click(t, tt, i18n.T("取消"))
	s.navigate(env.Settings, "override")
	tt.Frame()
	click(t, tt, i18n.T("查看…"))
	c.frame("runtime config dialog", tt)
	click(t, tt, i18n.T("关闭"))
	s.navigate(env.Settings, "general")
	tt.Frame()
	clickScrolled(t, tt, i18n.T("导出…"))
	c.frame("export dialog", tt)
	click(t, tt, i18n.T("取消"))
	s.navigate(env.Settings, "tun")
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("TUN 模式（增强模式）")); ok {
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
		c.frame("helper install dialog", tt)
		click(t, tt, i18n.T("取消"))
	} else {
		t.Errorf("no TUN switch: %q", tt.Texts())
	}

	// Subscriptions: the import dialog, the row menu, view config, edit.
	s.navigate(env.Subs, "import-url")
	c.frame("import dialog", tt)
	click(t, tt, i18n.T("取消"))
	tt.Frame()
	click(t, tt, i18n.Tf("更多 %s", "备用机场"))
	for _, m := range tt.Menu() {
		c.text("subscription menu", m)
	}
	if err := tt.ChooseMenuItem(i18n.T("查看配置")); err != nil {
		t.Fatal(err)
	}
	c.frame("view config dialog", tt)
	click(t, tt, i18n.T("关闭"))
	tt.Frame()
	click(t, tt, i18n.Tf("更多 %s", "备用机场"))
	if err := tt.ChooseMenuItem(i18n.T("编辑…")); err != nil {
		t.Fatal(err)
	}
	c.frame("edit subscription dialog", tt)
	click(t, tt, i18n.T("取消"))
	tt.Frame()
	click(t, tt, i18n.Tf("更多 %s", "备用机场"))
	if err := tt.ChooseMenuItem(i18n.T("删除")); err != nil {
		t.Fatal(err)
	}
	settleToast(tt)
	c.frame("subscription deleted", tt)
	click(t, tt, i18n.T("撤销|删除"))
	tt.Frame()
	click(t, tt, i18n.Tf("更多 %s", "备用机场"))
	if err := tt.ChooseMenuItem(i18n.T("使用此订阅")); err != nil {
		t.Fatal(err)
	}
	c.frame("invalid config dialog", tt)
	click(t, tt, i18n.T("关闭"))

	// What a failed import says.
	for _, link := range []string{"https://example.com/fail", "example.com"} {
		s.navigate(env.Subs, "import-url:"+link)
		tt.Frame()
		pressDialog(t, tt, i18n.T("导入"))
		pass(tt, time.Second)
		c.frame("import of "+link, tt)
		if !importOpen(tt) {
			t.Fatalf("the import of %s did not fail: %q", link, tt.Texts())
		}
		click(t, tt, i18n.T("取消"))
		settleToast(tt)
	}
	// The aggregate subscription editor: both modes, the preview and the
	// dialogs. A new one's generated groups are in English.
	pass(tt, time.Minute) // the toast of the step above, over the editor's footer
	tt.Frame()
	click(t, tt, i18n.T("导入"))
	if err := tt.ChooseMenuItem(i18n.T("新建聚合订阅…")); err != nil {
		t.Fatal(err)
	}
	c.frame("aggregate editor (quick)", tt)
	scrollTo(t, tt, i18n.T("我的模板"))
	click(t, tt, i18n.T("我的模板"))
	c.frame("aggregate my templates", tt)
	click(t, tt, i18n.T("关闭"))
	settleToast(tt) // the dialog's exit
	click(t, tt, i18n.T("保存为模板"))
	c.frame("aggregate save template", tt)
	click(t, tt, i18n.T("取消"))
	settleToast(tt)
	click(t, tt, i18n.T("高级模式"))
	c.frame("aggregate editor (advanced)", tt)
	for _, dlg := range []string{"自动处理", "批量编辑"} {
		click(t, tt, i18n.T(dlg))
		c.frame("aggregate "+dlg, tt)
		click(t, tt, i18n.T("取消"))
		settleToast(tt)
	}
	click(t, tt, i18n.T("生成配置"))
	c.frame("aggregate preview (empty source)", tt)
	click(t, tt, "YAML")
	c.frame("aggregate yaml view", tt)
	click(t, tt, i18n.T("取消"))
	tt.Frame()

	// Rules: the add form and the test dialog.
	s.navigate(env.Rules, "")
	tt.Frame()
	click(t, tt, i18n.T("添加规则"))
	c.frame("rule form", tt)
	click(t, tt, i18n.T("取消"))
	tt.Frame()
	click(t, tt, i18n.T("测试地址"))
	c.frame("rule test dialog", tt)

	// Connections: the detail panel.
	s.navigate(env.Conns, "")
	tt.Frame()
	click(t, tt, "www.google.com:443")
	c.frame("connection detail", tt)

	// 检测: before a check, then each state with every line opened.
	s.navigate(env.Probe, "")
	tt.Frame()
	c.frame("probe", tt)
	c.data = append(c.data, "只能看到自制剧", "网络已变化，请重新检测", "另一个 TUN（utun4）正在接管本机流量。请先关闭那个软件的 TUN 再检测。", "由另一个 TUN 接管，未判断") // the sample's; the service's texts have their English
	for _, state := range []fake.ProbeSample{fake.ProbeInProgress, fake.ProbeOneAddress, fake.ProbeTwoAddresses, fake.ProbeSourcesFailed, fake.ProbeMixed, fake.ProbeStale, fake.ProbeLeakNotice, fake.ProbeListsPending} {
		api.ShowProbe("东京 03", state)
		// The sample's WebRTC advice is shorter than the service's, whose
		// texts have their English.
		for _, it := range api.LeakCheck().Items {
			if it.Name == model.LeakItemWebRTC {
				c.data = append(c.data, it.Detail)
			}
		}
		tt.Frame()
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleDisclosure && !a.Expanded {
				_ = tt.Click(a.Name)
			}
		}
		untilStill(tt, 30, func() {
			pass(tt, time.Second)
			tt.Frame()
		})
		c.frame(fmt.Sprintf("probe state %d", state), tt)
	}
	click(t, tt, i18n.T("更多"))
	for _, item := range tt.Menu() {
		c.text("probe report menu", item)
	}
	tt.CloseMenu()
	tt.Frame()
	for _, m := range []moreSample{
		allOn(fake.StabilityInProgress, fake.HistoryEmpty), allOn(fake.StabilityChanged, fake.HistoryChanged),
		{on: true, probe: fake.ProbeTwoAddresses, reach: fake.ReachNoExit, stability: fake.StabilityFailed, history: fake.HistoryTwoNetworks},
		{on: true, probe: fake.ProbeOneAddress, reach: fake.ReachInProgress, stability: fake.StabilityStopped, history: fake.HistoryFamilies, lists: listsOld},
		{on: true, stability: fake.StabilityOneFailed, history: fake.HistorySteady, lists: listsNever},
	} {
		m.show(t, api, s)
		untilStill(tt, 30, func() {
			pass(tt, time.Second)
			tt.Frame()
		})
		c.frame(fmt.Sprintf("probe more %+v", m), tt)
		openCheckSettings(t, s, tt)
		c.frame(fmt.Sprintf("check settings %+v", m), tt)
		click(t, tt, i18n.T("关闭"))
		tt.Frame()
		s.env.API = api
	}

	// Network: the DNS tab and the add-site dialog on 连通性.
	s.navigate(env.Net, "")
	tt.Frame()
	click(t, tt, "DNS")
	c.frame("net DNS tab", tt)
	click(t, tt, i18n.T("连通性"))
	tt.Frame()
	click(t, tt, i18n.T("＋ 添加网站"))
	c.frame("add site dialog", tt)
	click(t, tt, i18n.T("取消"))
	tt.Frame()

	// The global search: empty, then matching every group.
	s.OpenSearch()
	c.frame("global search", tt)
	for _, q := range []string{"dns", "a", "hong"} {
		s.pal.query = q
		c.frame("global search "+q, tt)
	}
	s.pal = palette{}
	tt.Frame()

	// Shell dialogs: quit confirmation, error detail, recovery.
	s.AskQuit(func() {})
	c.frame("quit confirmation", tt)
	click(t, tt, i18n.T("取消"))
	s.run(func() error {
		return errors.New(i18n.Tf("下载失败：无法连接到 %s，请检查网络或链接", "a.example"))
	}, "")
	c.frame("error toast", tt)
	click(t, tt, i18n.T("查看详情"))
	c.frame("error detail", tt)
	click(t, tt, i18n.T("关闭"))
	api.SetPendingRecovery(true)
	s.recovery = true
	c.frame("recovery dialog", tt)
	answer(t, tt, i18n.T("恢复为关闭"))
	tt.Frame()

	// Notices and system notifications.
	system := spySystem(s.sys)
	s.hiddenFlag = ""
	s.Closing(func() {})
	c.frame("closing the window", tt)
	answer(t, tt, i18n.T("继续运行"))
	down := app.NewNotice(app.EvConnDown, i18n.T("连接已中断"), i18n.T("内核意外退出，重新启动失败。"))
	queueNotice(s, down)
	s.sys.tell(down)
	for _, n := range system.told() {
		c.text("notification", n)
	}
	c.frame("core crash toast", tt)

	// The tray menu and status line in every core state.
	tr := &tray{h: s}
	st := api.Status()
	for _, core := range []model.CoreState{model.CoreRunning, model.CoreStarting, model.CoreError, model.CoreMissing, model.CoreStopped} {
		st.Core = core
		c.text("tray status", statusLine(st))
	}
	px := api.Proxies()
	g, ok := mainGroup(px, st)
	c.menu("tray menu", tr.build(st, px, api.Subscriptions(), g, ok, "CmdOrCtrl+Shift+S", nil).Items())

	// Formatting helpers and titles.
	for _, p := range env.Order {
		c.text("title", env.Title(p))
	}
	c.text("core download", env.CoreDownloadText(model.CoreDownload{Active: true, Phase: "下载", Version: "v1", Bytes: 1, Total: 2}))
	c.text("core download", env.CoreDownloadText(model.CoreDownload{Active: true, Phase: "启动"}))
	c.text("delay", env.FmtDelay(-1, false))
	for _, s := range []string{env.RuleTypeName("DOMAIN"), env.TargetName("DIRECT"), env.TargetName("REJECT"), env.ModeName(model.ModeRule)} {
		c.text("format", s)
	}
}

// TestLanguageSettingAppliesAtOnce switches the language through the
// settings and expects the next frame, the tray signature and the window
// title to follow without a restart.
func TestLanguageSettingAppliesAtOnce(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api, s, _ := newTest(t)
	tt := ui.NewTester(s.View, 1180, 900)
	s.navigate(env.Settings, "general")
	tt.Frame()
	if !tt.HasText("语言") || !tt.HasText("简体中文") {
		t.Fatalf("language row missing: %q", tt.Texts())
	}
	for _, lang := range translations {
		s.navigate(env.Settings, "general")
		set := api.Settings()
		set.Language = lang
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if i18n.Lang() != lang {
			t.Fatalf("language not applied: %s, want %s", i18n.Lang(), lang)
		}
		// The selector names each language in itself.
		if !tt.HasText(i18n.In(lang, "语言")) || !tt.HasText(i18n.Autonym(lang)) || tt.HasText("常规") {
			t.Fatalf("settings page not in %s: %q", lang, tt.Texts())
		}
		s.navigate(env.Overview, "")
		tt.Frame()
		if !tt.HasText(i18n.In(lang, "概览")) || !tt.HasText(i18n.In(lang, "出口")) || tt.HasText("概览") {
			t.Fatalf("overview not in %s: %q", lang, tt.Texts())
		}
	}
}

// scrollTo scrolls the panel under text until text is well inside the window
// and shows whole (a panel's footer covers its bottom, more of it the higher
// the font's lines are).
func scrollTo(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	_, end := windowSize(tt)
	for range 12 {
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("find %q", text)
		}
		whole := slices.ContainsFunc(layoutOf(tt), func(e *laidOut) bool { return e.text == text && r.H >= e.box.H-0.5 })
		if r.Y >= 120 && r.Y+r.H <= end-120 && whole {
			return
		}
		dy := float32(200)
		if r.Y < 120 {
			dy = -200
		}
		tt.Scroll(r.X, 300, 0, dy)
		tt.Frame()
	}
}
