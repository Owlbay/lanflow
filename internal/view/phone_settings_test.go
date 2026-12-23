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

// TestPhoneSettingsSections opens the settings' sections from 更多 › 设置: the
// top bar names each, and what a phone has not is left out.
func TestPhoneSettingsSections(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	tapTab(t, tt, i18n.T("更多"))
	phoneClick(t, tt, i18n.T("设置"))
	if tt.HasText("TUN") || tt.HasText("Agent") {
		t.Fatalf("设置 lists TUN or Agent: %q", tt.Texts())
	}
	hidden := map[string][]string{
		"general": {"开机时启动", "启动后自动开启系统代理", "启动时不显示窗口", "关闭窗口时", "全局快捷键", "配置文件夹", "应用更新"},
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
		s.phoneShowHub(true)
		tt.Frame()
		title := settingsTitle(key)
		phoneClick(t, tt, title)
		if s.Page() != env.Settings || s.phoneTitle() != title {
			t.Fatalf("%s: page %s title %q", key, s.Page(), s.phoneTitle())
		}
		if tt.HasText(i18n.T("设置分栏")) {
			t.Fatalf("%s: the desktop's tabs show", key)
		}
		shown := map[string]string{"general": "外观", "proxy": "实测节点出口位置", "dns": "DNS 设置来源", "kernel": "日志级别", "advanced": "IPv6", "sync": "同步位置"}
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

// settingsTitle is the name of a settings section, as 设置 lists it.
func settingsTitle(key string) string { return settings.TabTitleOf(key) }

// TestPhoneSettingsForms: on a phone DNS, 嗅探, 覆写 and 高级 are list
// rows — no text field, pop-up menu or segmented control on a section —
// and a row pushes its editor or choices, whose edits bring the 应用 bar.
func TestPhoneSettingsForms(t *testing.T) {
	_, s, tt := newPhoneTest(t)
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
	applyBar := i18n.T("有未应用的更改。应用时会重新生成配置、校验，并让内核重新加载。")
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
	phoneClick(t, tt, i18n.T("由澜流接管"))
	if s.phoneTitle() != settingsTitle("dns") || !tt.HasText(applyBar) {
		t.Fatalf("choosing 由澜流接管: title %q, no 应用 bar: %q", s.phoneTitle(), tt.Texts())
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
	if s.phoneTitle() != settingsTitle("dns") || tt.HasText("+.example.com") {
		t.Fatalf("删除此项 left %q: %q", s.phoneTitle(), tt.Texts())
	}

	phoneClick(t, tt, i18n.T("放弃")) // the 应用 bar's: no prompt on the way out

	// 嗅探: each protocol's switch, its ports a row pushing their editor.
	open("sniffer", "嗅探设置来源", "HTTP 端口", "QUIC 端口", "强制嗅探的域名")
	phoneClick(t, tt, i18n.T("嗅探设置来源"))
	phoneClick(t, tt, i18n.T("由澜流接管"))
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
// no text field, pop-up menu or segmented control on the lists, a row per
// action — and a row pushes its editor (saved on 完成, kept open on a bad
// value) or its choices.
func TestPhoneSettingsGeneralKernel(t *testing.T) {
	api, s, tt := newPhoneTest(t)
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
		{"general", []string{"外观", "导出设置…", "导入设置…", "导出诊断信息…", "清理缓存", "上报地址", "访问令牌"}},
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
				if a.Role == ui.RoleTabList && a.Name == i18n.T("页面") {
					continue // the shell's bottom bar
				}
				switch a.Role {
				case ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleTabList:
					t.Errorf("%s: a desktop control on a phone: %v %q", sec.key, a.Role, a.Name)
				}
			}
			tt.Scroll(195, 400, 0, 300)
			tt.Advance(time.Second)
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

	// An editor: 用户名 saves on 完成.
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
	phoneClick(t, tt, i18n.T("完成"))
	if got := api.Settings().WebDAV.User; got != "alice" {
		t.Fatalf("用户名 saved %q", got)
	}
	if got := s.phoneTitle(); got != i18n.T("同步") {
		t.Fatalf("完成 left %q open", got)
	}

	// A bad address keeps the editor open with its error.
	phoneClick(t, tt, i18n.T("服务器地址"))
	in, _ = tt.AccessByRole(ui.RoleTextField, i18n.T("服务器地址"))
	tt.ClickAt(in.Bounds.X+in.Bounds.W/2, in.Bounds.Y+in.Bounds.H/2)
	tt.Type("ftp://nas")
	tt.Frame()
	phoneClick(t, tt, i18n.T("完成"))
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

	api, s, tt := newPhoneTest(t)

	clickSwitch := func(label string) {
		t.Helper()
		bar, _ := tt.AccessByRole(ui.RoleTab, i18n.T("更多"))
		barTop := bar.Bounds.Y
		tt.Advance(time.Second)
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
			tt.Advance(time.Second)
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
	if hdr, ok := tt.Find(i18n.T("高级")); !ok || hdr.X > 80 || hdr.Y >= 105 {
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
			if a.Role == ui.RoleTabList && a.Name == i18n.T("页面") {
				continue
			}
			switch a.Role {
			case ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleTabList:
				t.Errorf("Material general: desktop control %v %q on phone", a.Role, a.Name)
			}
		}
		tt.Scroll(195, 400, 0, 300)
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}

	s.navigate(env.Settings, "general")
	tt.Frame()
	// Verify MaterialSwitchRow is full-row tappable (scroll back into view, then tap on left label area).
	var swNotify ui.AccessInfo
	var swOK bool
	for range 16 {
		swNotify, swOK = tt.AccessByRole(ui.RoleSwitch, i18n.T("通知栏实时速度"))
		if swOK && swNotify.Bounds.W > 0 && swNotify.Bounds.H > 0 && swNotify.Bounds.Y >= 110 {
			break
		}
		tt.Scroll(195, 400, 0, -250)
		tt.Advance(time.Second)
		tt.Frame()
	}
	if !swOK || swNotify.Bounds.W < 250 {
		t.Fatalf("expected full-width MaterialSwitchRow for 通知栏实时速度, got ok=%v bounds=%+v", swOK, swNotify.Bounds)
	}
	tt.FingerDown(swNotify.Bounds.X+24, swNotify.Bounds.Y+swNotify.Bounds.H/2)
	tt.FingerUp(swNotify.Bounds.X+24, swNotify.Bounds.Y+swNotify.Bounds.H/2)
	tt.Frame()
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	s.navigate(env.Settings, "general")
	tt.Frame()
	clickSwitch(i18n.T("保持后台唤醒锁"))
	s.navigate(env.Settings, "general")
	tt.Frame()
	phoneClick(t, tt, i18n.T("电池策略"))
	phoneClick(t, tt, i18n.T("省电"))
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

	// 3. English coverage across the first tabs, 更多, Settings and pushed App-Proxy page.
	t.Run("english-material", func(t *testing.T) {
		i18n.SetLang(i18n.EN)
		t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
		c := &englishChecker{t: t, data: append(api.DataStrings(), i18n.Autonym(i18n.ZH), "Chrome", "Telegram", "YouTube", "WeChat", "Alipay", "X", "Settings", "Android System WebView"), seen: map[string]bool{}}
		for _, p := range []env.Page{env.Overview, env.Proxies, env.Subs} {
			s.phoneHub = false
			s.navigate(p, "")
			c.frame("material "+string(p), tt)
		}
		s.phoneShowHub(false)
		c.frame("material 更多", tt)
		s.phoneShowHub(true)
		c.frame("material settings hub", tt)
		for _, key := range []string{"general", "proxy", "proxy:app-proxy"} {
			s.phoneHub = false
			s.navigate(env.Settings, key)
			tt.Frame()
			time.Sleep(30 * time.Millisecond)
			c.frame("material settings "+key, tt)
		}
	})
}
