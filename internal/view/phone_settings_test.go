package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// phoneSettingsTabs are the settings sections of a phone: TUN (the VPN is
// the phone's TUN) and Agent (no local API on a phone) are left out.
var phoneSettingsTabs = []string{"general", "theme", "proxy", "dns", "sniffer", "override", "kernel", "advanced", "sync", "permissions", "about"}

// sectionChips are the sections in the strip under 设置's title, by name.
func sectionChips(tt *ui.Tester) map[string]ui.AccessInfo {
	chips := map[string]ui.AccessInfo{}
	strip, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("设置分栏"))
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleTab && strip.Bounds.H > 0 && a.Bounds.Y >= strip.Bounds.Y && a.Bounds.Y < strip.Bounds.Y+strip.Bounds.H {
			chips[a.Name] = a
		}
	}
	return chips
}

// phonePickSection taps a section's chip, which it scrolls into sight.
func phonePickSection(t *testing.T, tt *ui.Tester, key string) {
	t.Helper()
	settlePhone(tt)
	name := settings.TabTitleOf(key)
	for range 8 {
		chip, ok := sectionChips(tt)[name]
		if !ok {
			t.Fatalf("no section %q: %q", name, tt.Texts())
		}
		mid := chip.Bounds.X + chip.Bounds.W/2
		if mid > 20 && mid < 370 {
			tapAt(tt, chip.Bounds)
			settlePhone(tt)
			return
		}
		dx := float32(150)
		if mid <= 20 {
			dx = -dx
		}
		tt.Scroll(195, chip.Bounds.Y+chip.Bounds.H/2, dx, 0)
		settlePhone(tt)
	}
	t.Fatalf("section %q does not scroll into sight", name)
}

// TestPhoneSettingsSections: 更多 › 设置 opens the section shown last, under a
// strip of all of them; what a phone has not is left out.
func TestPhoneSettingsSections(t *testing.T) { mobileLooks(t, testPhoneSettingsSections) }

func testPhoneSettingsSections(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	tapTab(t, tt, i18n.T("更多"))
	phoneClick(t, tt, i18n.T("设置"))
	settlePhone(tt)
	if chips := sectionChips(tt); len(chips) != len(phoneSettingsTabs) {
		t.Fatalf("设置 has the sections %v", chips)
	}
	hidden := map[string][]string{
		"general": {"开机时启动", "启动后自动开启系统代理", "启动时不显示窗口", "关闭窗口时", "全局快捷键", "配置文件夹", "应用更新", "反馈上报"},
		"about":   {"应用更新", "关窗不断网", "接入 AI agent"},
		"proxy":   {"允许局域网连接", "不走代理的地址"},
		"kernel":  {"内核更新", "安装其他版本…", "内核文件"},
	}
	// Android's VPN has no local ports, capture or core restart of its
	// own; iOS keeps them.
	androidOnly := map[string][]string{
		"general":  {"抓包（HTTPS 解密）"},
		"proxy":    {"代理端口"},
		"kernel":   {"重启内核"},
		"advanced": {"HTTP 端口", "SOCKS 端口", "代理认证", "进程匹配", "出站网卡", "本机 DNS 监听"},
	}
	for key, txts := range androidOnly {
		if env.Material() {
			hidden[key] = append(hidden[key], txts...)
		}
	}
	for _, key := range phoneSettingsTabs {
		phonePickSection(t, tt, key)
		page := s.getPage(env.Settings).(*settings.Page)
		if s.Page() != env.Settings || page.Tab() != key || s.phoneTitle() != i18n.T("设置") {
			t.Fatalf("%s: page %s, section %s, title %q", key, s.Page(), page.Tab(), s.phoneTitle())
		}
		// The chip is in sight, and still chosen on the way back from 更多.
		tapTab(t, tt, i18n.T("更多"))
		phoneClick(t, tt, i18n.T("设置"))
		settlePhone(tt)
		if chip := sectionChips(tt)[settings.TabTitleOf(key)]; !chip.Selected || chip.Bounds.X < 0 || chip.Bounds.X+chip.Bounds.W > 390 {
			t.Fatalf("%s opened again: its chip is %+v", key, chip)
		}
		shown := map[string]string{"general": "语言", "theme": "外观", "proxy": "实测节点出口位置", "dns": "DNS 设置来源", "kernel": "日志级别", "advanced": "IPv6", "sync": "同步位置", "permissions": "还没有用到系统授权", "about": "主要功能"}
		if want, ok := shown[key]; ok && !tt.HasText(i18n.T(want)) {
			t.Fatalf("%s does not show %q: %q", key, want, tt.Texts())
		}
		for _, txt := range hidden[key] {
			if envtestHasScrolled(tt, i18n.T(txt)) {
				t.Errorf("%s shows %q on a phone", key, txt)
			}
		}
		if !env.Material() {
			for _, txt := range androidOnly[key] {
				if !envtestHasScrolled(tt, i18n.T(txt)) {
					t.Errorf("%s does not show %q on iOS", key, txt)
				}
			}
		}
	}
}

// TestHapticsOffFromStart: 触感反馈 turned off in 设置 stays off in the next
// start, before 设置 is opened; on, it plays.
func TestHapticsOffFromStart(t *testing.T) {
	ticks := 0
	t.Cleanup(env.CatchHaptics(func(env.HapticKind) { ticks++ }))
	t.Cleanup(func() { env.SetHaptics(true) })
	api, s, tt := newPhoneTest(t)
	flip := func() {
		t.Helper()
		s.navigate(env.Settings, "general")
		settlePhone(tt)
		sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("触感反馈"))
		if !ok {
			t.Fatalf("no 触感反馈: %q", tt.Texts())
		}
		tapAt(tt, sw.Bounds)
		settlePhone(tt)
	}
	for _, off := range []bool{true, false} {
		flip()
		env.SetHaptics(off) // the new process knows nothing of it
		next := New(api, Options{Mobile: true, Sync: true})
		t.Cleanup(next.Close)
		ticks = 0
		env.Haptic(env.HapticSelect)
		if next.pageIfCreated(env.Settings) != nil || (ticks == 0) != off {
			t.Fatalf("turned off %v, started again: %d ticks", off, ticks)
		}
	}
}

// TestPhoneSettingsSearchLeft: 设置 left while searching opens next on the
// section shown last, not on what was searched for; turned to a tablet's
// layout, it keeps the search.
func TestPhoneSettingsSearchLeft(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	s.navigate(env.Settings, "dns")
	settlePhone(tt)
	search := func() {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("搜索设置"))
		if !ok {
			t.Fatalf("no search button: %q", tt.Texts())
		}
		tapAt(tt, b.Bounds)
		settlePhone(tt)
		tt.Type("ipv6")
		settlePhone(tt)
		if len(sectionChips(tt)) != 0 || !tt.HasText("IPv6") {
			t.Fatalf("not searching: %q", tt.Texts())
		}
	}
	search()
	tt.Key(0, ui.KeyBack)
	settlePhone(tt)
	if s.phoneTitle() != i18n.T("更多") {
		t.Fatalf("back leads to %q", s.phoneTitle())
	}
	phoneClick(t, tt, i18n.T("设置"))
	settlePhone(tt)
	if chip := sectionChips(tt)["DNS"]; !chip.Selected {
		t.Fatalf("opened again, it does not show DNS: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("搜索设置")); ok {
		t.Fatal("opened again, the search is still there")
	}

	search()
	resize(tt, 1180, 820)
	if f, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("搜索设置")); !ok || f.Value != "ipv6" {
		t.Fatalf("a tablet's layout searches for %q", f.Value)
	}
}

// TestPhoneDelayURLWhole: 测速地址 shows the whole address, under its label.
func TestPhoneDelayURLWhole(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	s.navigate(env.Settings, "proxy")
	for _, w := range []int{360, 390} {
		resize(tt, w, 844)
		row, ok := tt.Find(i18n.T("测速地址"))
		url, ok2 := tt.Find(api.Settings().DelayURL)
		if !ok || !ok2 || url.X != row.X+20 || url.W <= 150 { // from the row's start, more than a value takes
			t.Fatalf("%d wide: 测速地址 at %+v (%v), its address at %+v (%v)", w, row, ok, url, ok2)
		}
	}
	phoneClick(t, tt, i18n.T("测速地址"))
	if s.phoneTitle() != i18n.T("测速地址") {
		t.Fatalf("测速地址 pushed %q", s.phoneTitle())
	}
}

// TestPhoneSettingsForms: on a phone DNS, 嗅探, 覆写 and 高级 are list
// rows — no text field, pop-up menu or segmented control on a section —
// and a row pushes its editor or choices, whose edits bring the 应用 bar.
func TestPhoneSettingsForms(t *testing.T) { mobileLooks(t, testPhoneSettingsForms) }

func testPhoneSettingsForms(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	noForms := func(where string) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			switch a.Role {
			case ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleRadioGroup:
				t.Errorf("%s: a desktop control (role %v) %q on a phone", where, a.Role, a.Name)
			}
		}
	}
	open := func(key string, rows ...string) {
		t.Helper()
		s.navigate(env.Settings, key)
		tt.Frame()
		noForms(key)
		for _, r := range rows {
			if !envtestHasScrolled(tt, i18n.T(r)) {
				t.Errorf("%s: no row %q: %q", key, r, tt.Texts())
			}
			noForms(key)
		}
		s.navigate(env.Settings, key) // back to the top
		tt.Frame()
	}
	pushed := func(title string) {
		t.Helper()
		if got := s.phoneTitle(); got != i18n.T(title) {
			t.Fatalf("pushed %q, want %q: %q", got, title, tt.Texts())
		}
	}
	back := func() {
		t.Helper()
		if !s.phoneBack() {
			t.Fatal("nothing to go back from")
		}
		tt.Frame()
	}
	applyBar := i18n.T("有未应用的更改，应用时内核会重新加载。")
	typeInto := func(label, text string) {
		t.Helper()
		in, ok := tt.AccessByRole(ui.RoleTextField, i18n.T(label))
		if !ok {
			t.Fatalf("no field %q: %q", label, tt.Texts())
		}
		if in.Bounds.W < 300 {
			t.Errorf("field %q is %v pt wide: not the screen's width", label, in.Bounds.W)
		}
		tapAt(tt, in.Bounds)
		tt.Key(0, ui.KeyEnd)
		tt.Type(text)
		tt.Frame()
	}

	// DNS: the source and the mode are choices, the lists editors, the
	// per-domain servers a row each with 添加 at the end.
	open("dns", "DNS 设置来源", "模式", "上游服务器", "按域名指定服务器", "自定义 hosts")
	phoneClick(t, tt, i18n.T("DNS 设置来源"))
	pushed("DNS 设置来源")
	phoneClick(t, tt, i18n.T("由 Lanflow 接管"))
	if s.phoneTitle() != i18n.T("设置") || !tt.HasText(applyBar) {
		t.Fatalf("choosing 由 Lanflow 接管: title %q, no 应用 bar: %q", s.phoneTitle(), tt.Texts())
	}
	noForms("dns (taken over)")
	phoneClick(t, tt, i18n.T("上游服务器"))
	pushed("上游服务器")
	back()
	phoneClick(t, tt, "geosite:geolocation-!cn")
	pushed("按域名指定服务器")
	if !tt.HasText(i18n.T("删除此项")) {
		t.Fatalf("a server's editor has no 删除此项: %q", tt.Texts())
	}
	back()
	phoneClick(t, tt, i18n.T("添加服务器…"))
	pushed("按域名指定服务器")
	typeInto("域名或规则集", "+.example.com")
	back()
	if !envtestHasScrolled(tt, "+.example.com") {
		t.Fatalf("the added server has no row: %q", tt.Texts())
	}
	phoneClick(t, tt, "+.example.com")
	phoneClick(t, tt, i18n.T("删除此项"))
	if s.phoneTitle() != i18n.T("设置") || tt.HasText("+.example.com") {
		t.Fatalf("删除此项 left %q: %q", s.phoneTitle(), tt.Texts())
	}

	phoneClick(t, tt, i18n.T("放弃")) // the 应用 bar's: no prompt on the way out

	// 嗅探: each protocol's switch, its ports a row pushing their editor.
	open("sniffer", "嗅探设置来源", "HTTP 端口", "QUIC 端口", "强制嗅探的域名")
	phoneClick(t, tt, i18n.T("嗅探设置来源"))
	phoneClick(t, tt, i18n.T("由 Lanflow 接管"))
	phoneClick(t, tt, i18n.Tf("%s 端口", "HTTP"))
	pushed(i18n.Tf("%s 端口", "HTTP"))
	typeInto(i18n.Tf("%s 端口", "HTTP"), ", 81")
	back()
	if !envtestHasScrolled(tt, "80, 8080-8880, 81") || !tt.HasText(applyBar) {
		t.Fatalf("the ports' edit does not show or bring the 应用 bar: %q", tt.Texts())
	}

	phoneClick(t, tt, i18n.T("放弃"))

	// 覆写: an entry a row pushing its page, the ways to add action rows.
	open("override", "去广告规则", "新建…", "从链接导入…", "订阅使用的覆写", "运行时配置")
	phoneClick(t, tt, "去广告规则")
	pushed("去广告规则")
	for _, want := range []string{"编辑 YAML…", "更新", "复制链接", "删除覆写"} {
		if !envtestHasScrolled(tt, i18n.T(want)) {
			t.Errorf("an override's page has no %q: %q", want, tt.Texts())
		}
	}
	back()
	phoneClick(t, tt, i18n.T("从链接导入…"))
	pushed("从链接导入覆写")
	back()

	// 高级: pop-up menus are choices, the fields editors.
	open("advanced", "IPv6", "TCP 保活间隔", "地理数据加载", "缓存算法", "备用服务器 · 按 GeoIP 过滤")
	phoneClick(t, tt, i18n.T("地理数据加载"))
	pushed("地理数据加载")
	phoneClick(t, tt, i18n.T("省内存"))
	if !tt.HasText(applyBar) {
		t.Fatalf("a choice does not bring the 应用 bar: %q", tt.Texts())
	}
	phoneClick(t, tt, i18n.T("TCP 保活间隔"))
	pushed("TCP 保活间隔")
	typeInto("TCP 保活间隔", "30")
	back()
	if !envtestHasScrolled(tt, "30") {
		t.Fatalf("TCP 保活间隔 does not show 30: %q", tt.Texts())
	}
}

// TestPhoneSettingsGeneralKernel: 常规 and 内核 on a phone are list rows —
// no text field on the lists, and no menu but 语言's — and a row pushes its editor (saved on 完成, kept open on a bad
// value) or its choices.
func TestPhoneSettingsGeneralKernel(t *testing.T) { mobileLooks(t, testPhoneSettingsGeneralKernel) }

func testPhoneSettingsGeneralKernel(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	open := func(key string) {
		t.Helper()
		s.phoneHub = false
		s.navigate(env.Settings, key)
		tt.Frame()
	}
	for _, sec := range []struct {
		key  string
		want []string
	}{
		{"general", []string{"语言", "触感反馈", "设置文件", "诊断信息", "缓存"}},
		{"theme", []string{"外观", "主题色", "文字大小", "字体"}},
		{"about", []string{"主要功能", "使用文档", "更新日志", "Mihomo 许可证", "反馈问题", "上报地址", "访问令牌"}},
		{"sync", []string{"同步位置", "服务器地址", "保留份数", "立即备份", "测试连接", "服务器上的备份"}},
		{"kernel", []string{"内核版本", "日志级别", "GeoIP 数据库", "GEOIP 规则使用", "自动更新", "更新地理数据库", "GitHub 镜像", "镜像测速"}},
	} {
		open(sec.key)
		seen := map[string]bool{}
		for range 15 {
			for _, txt := range tt.Texts() {
				seen[txt] = true
			}
			for _, a := range tt.AccessAll() {
				if a.Name == i18n.T("语言") {
					continue
				}
				switch a.Role {
				case ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton:
					t.Errorf("%s: a desktop control on a phone: %v %q", sec.key, a.Role, a.Name)
				}
			}
			tt.Scroll(195, 400, 0, 300)
			pass(tt, time.Second)
			tt.Frame()
		}
		for _, w := range sec.want {
			if !seen[i18n.T(w)] {
				t.Errorf("%s: no %q row", sec.key, w)
			}
		}
		// Android trims capture and the core restart; iOS keeps them.
		trimmed := map[string]string{"general": "抓包（HTTPS 解密）", "kernel": "重启内核"}
		if txt, ok := trimmed[sec.key]; ok && seen[i18n.T(txt)] != !env.Material() {
			t.Errorf("%s: %q shown = %v on look %v", sec.key, txt, seen[i18n.T(txt)], mobile.Current())
		}
	}

	// An editor: 用户名 saves on 保存.
	open("sync")
	phoneClick(t, tt, i18n.T("用户名"))
	if got := s.phoneTitle(); got != i18n.T("用户名") {
		t.Fatalf("用户名 pushed %q", got)
	}
	in, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("用户名"))
	if !ok || in.Bounds.W < 300 {
		t.Fatalf("no full-width input: %+v %v", in.Bounds, ok)
	}
	tt.ClickAt(in.Bounds.X+in.Bounds.W/2, in.Bounds.Y+in.Bounds.H/2)
	tt.Type("alice")
	tt.Frame()
	phoneClick(t, tt, i18n.T("保存"))
	if got := api.Settings().WebDAV.User; got != "alice" {
		t.Fatalf("用户名 saved %q", got)
	}
	if got := s.phoneTitle(); got != i18n.T("设置") {
		t.Fatalf("保存 left %q open", got)
	}

	// A bad address keeps the editor open with its error.
	phoneClick(t, tt, i18n.T("服务器地址"))
	in, _ = tt.AccessByRole(ui.RoleTextField, i18n.T("服务器地址"))
	tt.ClickAt(in.Bounds.X+in.Bounds.W/2, in.Bounds.Y+in.Bounds.H/2)
	tt.Type("ftp://nas")
	tt.Frame()
	phoneClick(t, tt, i18n.T("保存"))
	if s.phoneTitle() != i18n.T("服务器地址") || !tt.HasText(i18n.T("WebDAV 地址须是以 http:// 或 https:// 开头的完整地址")) {
		t.Fatalf("a bad address closed the editor: %q %q", s.phoneTitle(), tt.Texts())
	}
	if api.Settings().WebDAV.URL != "" {
		t.Fatalf("a bad address was saved: %q", api.Settings().WebDAV.URL)
	}

	// A choice: 日志级别 › 调试.
	open("kernel")
	phoneClick(t, tt, i18n.T("日志级别"))
	if got := s.phoneTitle(); got != i18n.T("日志级别") {
		t.Fatalf("日志级别 pushed %q", got)
	}
	phoneClick(t, tt, i18n.T("调试"))
	if got := api.Settings().LogLevel; got != "debug" {
		t.Fatalf("日志级别 saved %q", got)
	}
}

// TestAndroidMaterialUIAndFeatures: what only Android has — 分应用代理, the
// notification's speed and the battery — works from 更多 and 设置.
func TestAndroidMaterialUIAndFeatures(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })

	api, s, tt := newPhoneSketch(t)

	clickSwitch := func(label string) {
		t.Helper()
		bar, _ := tt.AccessByRole(ui.RoleTab, i18n.T("更多"))
		barTop := bar.Bounds.Y
		pass(tt, time.Second)
		tt.Frame()
		for range 16 {
			info, ok := tt.AccessByRole(ui.RoleSwitch, label)
			if ok && info.Bounds.W > 0 && info.Bounds.H > 0 && info.Bounds.Y >= 100 && info.Bounds.Y+info.Bounds.H <= barTop-20 {
				x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
				tt.FingerDown(x, y)
				tt.FingerUp(x, y)
				tt.Frame()
				time.Sleep(30 * time.Millisecond)
				tt.Frame()
				return
			}
			dy := float32(200)
			if ok && (info.Bounds.Y < 100 || (info.Bounds.H == 0 && info.Bounds.Y < barTop/2)) {
				dy = -200
			}
			tt.Scroll(195, 400, 0, dy)
			pass(tt, time.Second)
			tt.Frame()
			tt.Frame()
		}
		t.Fatalf("switch %q not reachable: %q", label, tt.Texts())
	}

	// 1. Per-app proxy flow, from its row in 更多: smart auto-select presets (blocklist domestic + allowlist overseas) + icons + manual clear.
	tapTab(t, tt, i18n.T("更多"))
	phoneClick(t, tt, i18n.T("分应用代理"))
	if got := s.phoneTitle(); got != i18n.T("分应用代理") {
		t.Fatalf("expected pushed 分应用代理 page, got %q", got)
	}
	if png := api.AppIcon("com.android.chrome"); len(png) < 8 || string(png[:4]) != "\x89PNG" {
		t.Fatalf("expected valid PNG from fake AppIcon, got %d bytes", len(png))
	}
	phoneClick(t, tt, i18n.T("自动绕过国内应用（推荐）"))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := api.Settings().Android
		if st.AppProxyMode == model.AndroidAppProxyBlocklist && st.BypassSystemApps && len(st.AppProxyPackages) == 2 && tt.HasText("Chrome") {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	gotAutoBlock := api.Settings().Android
	if gotAutoBlock.AppProxyMode != model.AndroidAppProxyBlocklist || !gotAutoBlock.BypassSystemApps ||
		strings.Join(gotAutoBlock.AppProxyPackages, ",") != "com.eg.android.AlipayGphone,com.tencent.mm" {
		t.Fatalf("smart auto-bypass preset failed: %+v", gotAutoBlock)
	}

	phoneClick(t, tt, i18n.T("仅代理已选应用"))
	for range 15 {
		if api.Settings().Android.AppProxyMode == model.AndroidAppProxyAllowlist {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	phoneClick(t, tt, i18n.T("自动选取"))
	for range 20 {
		if len(api.Settings().Android.AppProxyPackages) == 4 {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	gotAutoAllow := api.Settings().Android.AppProxyPackages
	if strings.Join(gotAutoAllow, ",") != "com.android.chrome,com.google.android.youtube,com.twitter.android,org.telegram.messenger" {
		t.Fatalf("allowlist auto-select = %v", gotAutoAllow)
	}
	clickSwitch(i18n.T("显示系统应用"))
	if !envtestHasScrolled(tt, "Settings") {
		t.Fatalf("system app Settings not shown after toggling 显示系统应用: %q", tt.Texts())
	}
	phoneClick(t, tt, i18n.T("清空"))
	for range 15 {
		if len(api.Settings().Android.AppProxyPackages) == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	if got := api.Settings().Android.AppProxyPackages; len(got) != 0 {
		t.Fatalf("expected AppProxyPackages cleared, got %v", got)
	}
	// Verify per-app proxy search + cache invalidation + draft toggle.
	phoneClick(t, tt, i18n.T("搜索应用"))
	tt.Type("YouTube")
	tt.Frame()
	if !tt.HasText("YouTube") || tt.HasText("Chrome") {
		t.Fatalf("expected only YouTube filtered in app proxy search, got %q", tt.Texts())
	}
	phoneClick(t, tt, "com.google.android.youtube")
	if !tt.HasText(i18n.Tf("应用更改（已选 %d）", 1)) {
		t.Fatalf("expected draft apply button after selecting YouTube: %q", tt.Texts())
	}
	phoneClick(t, tt, i18n.T("放弃"))
	// Clear search query to verify cached list restores Chrome.
	phoneClick(t, tt, "Clear")
	tt.Frame()
	if !tt.HasText("Chrome") {
		t.Fatalf("expected Chrome restored after clearing search query: %q", tt.Texts())
	}

	// 2. Notification & Battery controls in 设置 › 常规.
	s.phoneHub = false
	s.navigate(env.Settings, "advanced")
	tt.Frame()
	tt.Frame()
	// Top bar title on Material pushed pages sits beside the back button (no 88pt iOS gap).
	if hdr, ok := tt.Find(i18n.T("设置")); !ok || hdr.X > 80 || hdr.Y >= 105 {
		t.Fatalf("expected Material pushed title near back button (X <= 80, Y < 105), got ok=%v bounds=%+v", ok, hdr)
	}
	s.navigate(env.Settings, "general")
	tt.Frame()
	for _, want := range []string{"通知栏实时速度", "电池策略", "保持后台唤醒锁", "系统电池优化", "请求忽略电池优化…"} {
		if !envtestHasScrolled(tt, i18n.T(want)) {
			t.Errorf("Material Settings general missing %q: %q", want, tt.Texts())
		}
	}
	s.phoneHub = false
	s.navigate(env.Settings, "general")
	tt.Frame()
	for range 15 {
		for _, a := range tt.AccessAll() {
			if a.Name == i18n.T("语言") {
				continue
			}
			switch a.Role {
			case ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton:
				t.Errorf("Material general: desktop control %v %q on phone", a.Role, a.Name)
			}
		}
		tt.Scroll(195, 400, 0, 300)
		pass(tt, 200*time.Millisecond)
		tt.Frame()
	}

	s.navigate(env.Settings, "general")
	tt.Frame()
	clickSwitch(i18n.T("通知栏实时速度"))
	s.navigate(env.Settings, "general")
	tt.Frame()
	clickSwitch(i18n.T("保持后台唤醒锁"))
	s.navigate(env.Settings, "general")
	tt.Frame()
	phoneClick(t, tt, i18n.T("电池策略"))
	phoneClick(t, tt, i18n.T("省电"))
	// What the exemption is for, until it is given.
	if !tt.HasText("锁屏后不容易断线") {
		t.Fatalf("no reason for the exemption: %q", tt.Texts())
	}
	// It is said of asking for it, not of the restricted state above.
	ask, _ := tt.Find(i18n.T("请求忽略电池优化…"))
	if why, _ := tt.Find("锁屏后不容易断线"); why.Y <= ask.Y {
		t.Fatalf("the reason is at %v, the request at %v", why, ask)
	}
	phoneClick(t, tt, i18n.T("请求忽略电池优化…"))
	for range 20 {
		set := api.Settings().Android
		bat := api.AndroidBatteryStatus()
		if !set.NotifySpeed && set.WakeLock && set.BatteryMode == model.AndroidBatteryPowerSaver && bat.IgnoringOptimizations {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
	}
	gotAndroid := api.Settings().Android
	if gotAndroid.NotifySpeed || !gotAndroid.WakeLock || gotAndroid.BatteryMode != model.AndroidBatteryPowerSaver {
		t.Fatalf("unexpected Android settings after UI updates: %+v", gotAndroid)
	}
	if !api.AndroidBatteryStatus().IgnoringOptimizations {
		t.Fatal("expected battery optimization exemption after clicking request")
	}
	tt.Frame()
	if tt.HasText("锁屏后不容易断线") {
		t.Fatalf("still said once exempt: %q", tt.Texts())
	}

	// 3. The first tabs, 更多, Settings and the pushed App-Proxy page in the other languages.
	for _, lang := range translations {
		t.Run("material-"+lang, func(t *testing.T) {
			i18n.SetLang(lang)
			t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
			c := newChineseChecker(t, lang, append(api.DataStrings(), "Chrome", "Telegram", "YouTube", "WeChat", "Alipay", "X", "Settings", "Android System WebView")...)
			for _, p := range []env.Page{env.Overview, env.Proxies, env.Subs} {
				s.phoneHub = false
				s.navigate(p, "")
				c.frame("material "+string(p), tt)
			}
			s.phoneShowHub()
			c.frame("material 更多", tt)
			for _, key := range []string{"general", "proxy", "proxy:app-proxy"} {
				s.phoneHub = false
				s.navigate(env.Settings, key)
				tt.Frame()
				time.Sleep(30 * time.Millisecond)
				c.frame("material settings "+key, tt)
			}
		})
	}
}
