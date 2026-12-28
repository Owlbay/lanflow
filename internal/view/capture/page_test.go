package capture

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func testEnv(api *fake.Fake, arg *string) (*env.Env, *[]string) {
	var toasts []string
	e := &env.Env{API: api, Kit: env.Basic(), Mac: true,
		Navigate: func(env.Page, string) {},
		Arg: func(env.Page) string {
			a := *arg
			*arg = ""
			return a
		},
		Toast: func(m string, bad bool) { toasts = append(toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				toasts = append(toasts, err.Error())
			} else if ok != "" {
				toasts = append(toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) { onOK() },
		Redraw:  func() {},
	}
	return e, &toasts
}

// newTester shows a page by itself with the app's theme, as on a computer.
func newTester(view func(c *ui.Context), w, h int) *ui.Tester {
	return ui.NewTester(envtest.Themed(env.FormDesktop, view), w, h)
}

// choose opens the ⋯ menu of the header and chooses an item.
func choose(t *testing.T, tt *ui.Tester, item string) {
	t.Helper()
	if err := tt.Click(i18n.T("更多")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(item); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
}

// clickSwitch clicks the HTTPS 解密 switch.
func clickSwitch(t *testing.T, tt *ui.Tester) {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("HTTPS 解密"))
	if !ok {
		t.Fatalf("no switch: %q", tt.Texts())
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	tt.Frame()
}

func TestListDetailAndMasking(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	if !tt.HasText("api.github.com") || !tt.HasText("pinned.example.com") {
		t.Fatalf("rows missing: %q", tt.Texts())
	}
	// select the OAuth request (form body with a password)
	p.sel = 3
	tt.Frame()
	waitDetail(t, p, tt)
	if err := tt.Click("请求体"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	body := strings.Join(tt.Texts(), "\n")
	if strings.Contains(body, "hunter2hunter2") || strings.Contains(body, "abcdef123456") || !strings.Contains(body, "grant_type=password") {
		t.Fatalf("form body not masked:\n%s", body)
	}
	if err := tt.Click("请求头"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "ghp_abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatal("authorization header shown unmasked")
	}
	p.reveal = true
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "ghp_abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatal("reveal did not show the value")
	}
	// URL query values masked in the list
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "access_token=abcdef0123456789") {
		t.Fatal("token in the path column")
	}
}

func waitDetail(t *testing.T, p *Page, tt *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		p.det.Lock()
		ok := !p.det.loading && p.det.d.Flow.ID == p.sel
		p.det.Unlock()
		if ok {
			tt.Frame()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("detail did not load")
}

func TestSwitchAndAddHost(t *testing.T) {
	api := fake.NewInstant()
	arg := "add-host:new.example.org"
	e, toasts := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	st := api.CaptureStatus()
	found := false
	for _, d := range st.Settings.Domains {
		found = found || d == "new.example.org"
	}
	if !found || !st.Enabled {
		t.Fatalf("add-host did not add and turn on: %+v %v", st.Settings.Domains, *toasts)
	}
	if !tt.HasText("3 个主机 · 1 个程序") {
		t.Fatalf("what is decrypted is missing: %q", tt.Texts())
	}
	clickSwitch(t, tt)
	if api.CaptureStatus().Enabled {
		t.Fatal("not turned off")
	}
}

// The figures of a row fit their columns (padded 10 on each side), and the
// columns the room there is, some of them left out where it is narrow: on a
// tablet held upright, and beside the detail.
func TestColumnsFit(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	p := New(e)
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		for _, room := range []float32{1000, 724, 592, 304} {
			var ids []string
			ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
				var sum float32
				ids = nil
				size, _ := env.TextStyle(c, env.TextBody)
				for _, col := range p.fitColumns(c, room) {
					ids = append(ids, col.ID)
					sum += max(col.Width, col.MinWidth)
					if s := widestFigures[col.ID]; s != "" {
						if w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Features: "tnum"}); w > col.Width-20 {
							t.Errorf("%s: %q takes %v of %v", col.ID, s, w, col.Width-20)
						}
					}
				}
				if sum > room {
					t.Errorf("form %d: columns take %v of %v", form, sum, room)
				}
			}), 1000, 600)
			t.Logf("form %d, room %v: %v", form, room, ids)
			if ids[len(ids)-1] != "more" || !slices.Contains(ids, "result") || !slices.Contains(ids, "host") {
				t.Errorf("room %v: columns %v", room, ids)
			}
			if room == 1000 && len(ids) != len(columns) {
				t.Errorf("room %v: columns %v left out", room, ids)
			}
		}
	}
}

// The detail's tabs are a drop-down where their titles do not fit the
// panel, as in English, so that each can be reached.
func TestDetailTabsReachable(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		arg := ""
		e, _ := testEnv(fake.NewInstant(), &arg)
		p := New(e)
		tt := newTester(p.View, 1180, 780)
		if err := tt.Click("login.example.com/oauth/token"); err != nil {
			t.Fatal(err)
		}
		waitDetail(t, p, tt)
		last := i18n.T("响应体")
		if lang == i18n.ZH {
			r, ok := tt.Find(last)
			if !ok || r.X+r.W > 1180 {
				t.Errorf("zh: last tab at %+v (%v)", r, ok)
			}
			continue
		}
		if r, ok := tt.Find(last); ok {
			t.Errorf("en: tabs still in a row, the last at %+v", r)
		}
		if err := tt.Click(i18n.T("详情页签")); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(last); err != nil {
			t.Fatal(err)
		}
		if p.tab != 4 {
			t.Errorf("en: tab %d after choosing %q", p.tab, last)
		}
	}
}

// noteKit keeps the notes of the sections drawn, which env.Basic drops.
type noteKit struct {
	env.Kit
	notes string
}

func (k *noteKit) Section(c *ui.Context, title, note string, body func()) {
	k.notes += note + "\n"
	k.Kit.Section(c, title, note, body)
}

// Only macOS has .app bundles to speak of.
func TestAppNoteByPlatform(t *testing.T) {
	for _, mac := range []bool{true, false} {
		arg := ""
		e, _ := testEnv(fake.NewInstant(), &arg)
		kit := &noteKit{Kit: e.Kit}
		e.Mac, e.Kit = mac, kit
		tt := newTester(New(e).View, 1180, 1400)
		if err := tt.Click("选择范围…"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(kit.notes, ".app"); got != mac {
			t.Errorf("mac %v: note names .app: %v", mac, got)
		}
	}
}

// The first-run explanation speaks of the system proxy where there is one.
func TestIntroByPlatform(t *testing.T) {
	const quic = "系统代理模式下 HTTP/3（QUIC）不经过代理，看不到。"
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		arg := ""
		api := fake.NewInstant()
		set := api.CaptureStatus().Settings
		set.Acknowledged = false
		if err := api.SaveCaptureSettings(set); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(api, &arg)
		e.SetForm(form)
		p := New(e)
		p.edit(set)
		texts := strings.Join(newTester(p.View, 390, 2000).Texts(), "\n")
		if !strings.Contains(texts, "证书固定的应用") {
			t.Fatalf("%v: no explanation: %q", form, texts)
		}
		if got := strings.Contains(texts, "• "+quic); got != (form == env.FormDesktop) || !got && strings.Contains(texts, "系统代理") {
			t.Errorf("%v: %q", form, texts)
		}
	}
}

func TestStatusText(t *testing.T) {
	st := model.CaptureStatus{Enabled: true, Domains: 2, Apps: 1, Until: time.Now().Add(90 * time.Second)}
	if got := StatusText(st); !strings.HasPrefix(got, "解密中 · 2 个主机 · 1 个程序 · 剩余 01:") {
		t.Fatal(got)
	}
}

func TestEnglish(t *testing.T) {
	i18n.SetLang("en")
	defer i18n.SetLang("zh")
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	p.sel = 1
	waitDetail(t, p, tt)
	for _, tab := range []int{0, 1, 2, 3, 4} {
		p.tab = tab
		tt.Frame()
		for _, s := range tt.Texts() {
			if hasCJK(s) && !strings.Contains(s, "证书固定：") {
				t.Errorf("tab %d: Chinese in English UI: %q", tab, s)
			}
		}
	}
	p.editing = true
	tt.Frame()
	for _, s := range tt.Texts() {
		if hasCJK(s) {
			t.Errorf("editor: Chinese in English UI: %q", s)
		}
	}
}

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff || r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef {
			return true
		}
	}
	return false
}

// Every connection is listed, decrypted or not (as Surge's 最近请求); an
// undecrypted one offers decrypting its host, which adds it to the
// selection.
func TestConnectionsListedAndDecryptFromRow(t *testing.T) {
	api := fake.NewInstant()
	api.ClearCaptureFlows(0)
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	if !tt.HasText("slack.com") || tt.HasText("未解密") {
		t.Fatalf("connections not listed: %q", tt.Texts())
	}
	var slack model.CaptureFlow
	for _, f := range p.rows(false) {
		if f.Host == "slack.com" {
			slack = f
		}
	}
	if slack.ID >= 0 || slack.Port != 443 || slack.Process != "Slack" {
		t.Fatalf("slack row = %+v", slack)
	}
	p.sel = slack.ID
	tt.Frame()
	if err := tt.Click("解密此主机"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := api.CaptureStatus().Settings.Domains; len(d) == 0 || d[len(d)-1] != "slack.com" {
		t.Fatalf("selection = %v", d)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "这条连接建立于解密生效之前") || tt.HasText("解密此主机") {
		t.Fatalf("detail does not show the host as chosen: %q", tt.Texts())
	}
	// 只看已解密 hides the connections
	p.onlyDec = true
	tt.Frame()
	if tt.HasText("slack.com") {
		t.Fatal("connection shown with 只看已解密")
	}
}

// Sorted by time, connections and decrypted records interleave by start
// (connections have negative IDs and once all sank to the bottom).
func TestTimeSortInterleavesConnections(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	rows := p.rows(false)
	for i := 1; i < len(rows); i++ {
		if rows[i].Start.After(rows[i-1].Start) {
			t.Fatalf("row %d (%s %s) newer than row %d (%s %s)", i, rows[i].Host, rows[i].Start, i-1, rows[i-1].Host, rows[i-1].Start)
		}
	}
	if fmtDur(850) != "850 ms" || fmtDur(2049) != "2.0 s" || fmtDur(75000) != "75 s" {
		t.Fatal("fmtDur")
	}
}

// With 抓包 off in the settings the page only offers to turn it on.
func TestDisabledOffersEnable(t *testing.T) {
	api := fake.NewInstant()
	set := api.Settings()
	set.CaptureEnabled = false
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	if !tt.HasText("抓包未启用") || tt.HasText("api.github.com") {
		t.Fatalf("disabled page: %q", tt.Texts())
	}
	if err := tt.Click("启用抓包"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !api.Settings().CaptureEnabled || !tt.HasText("api.github.com") {
		t.Fatalf("not enabled: %q", tt.Texts())
	}
}

func TestBodySearchUIAndLeftoverBanner(t *testing.T) {
	api := fake.NewInstant()
	if err := api.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	api.SetCaptureLeftoverRoots([]string{"AA11BB22"})
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	p.async = func(fn func()) { fn() }
	tt := newTester(p.View, 1300, 800)

	// Leftover root banner and cleanup confirm.
	if !tt.HasText("系统信任库中还有 1 个旧版 Lanflow 根证书。") || !tt.HasText("清理旧证书") {
		t.Fatalf("leftover banner missing: %q", tt.Texts())
	}
	if err := tt.Click("清理旧证书"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // the banner closes
	if len(api.CaptureLeftoverRoots()) != 0 || tt.HasText("清理旧证书") {
		t.Fatalf("leftover roots not cleared: %v", api.CaptureLeftoverRoots())
	}

	// Body search matches response bodies ("octocat" is only in JSON bodies of flows 1 and 2, not URL/host).
	p.query = "octocat"
	tt.Frame()
	if tt.HasText("api.github.com") {
		t.Fatalf("summary filter should not match body-only keyword before 搜正文: %q", tt.Texts())
	}
	if err := tt.Click("搜正文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("正文搜索“octocat”：命中 2 条记录（同时保留地址匹配项）。") || !tt.HasText("api.github.com") {
		t.Fatalf("body search results not shown: %q", tt.Texts())
	}
	tt.Advance(time.Second) // the banner opens
	if err := tt.Click("清除正文搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("api.github.com") {
		t.Fatalf("clearing body search should hide body-only matches again: %q", tt.Texts())
	}
}

// A request that got no response says so in words, in the list as in the
// tag's tooltip why; what was passed through on purpose does not.
func TestFailedOutcome(t *testing.T) {
	const why = "响应解析失败"
	for _, x := range []struct {
		name, text, kind string
		f                model.CaptureFlow
	}{
		{"no response", "失败", "red", model.CaptureFlow{Done: true, Error: why, Flags: []string{model.FlowDecrypted}}},
		{"no response, cut", "失败", "red", model.CaptureFlow{Done: true, Error: why, Flags: []string{model.FlowDecrypted, model.FlowTruncated}}},
		{"under way", "", "", model.CaptureFlow{Flags: []string{model.FlowDecrypted}}},
		{"failed after the status", "200", "green", model.CaptureFlow{Done: true, Status: 200, Error: why, Flags: []string{model.FlowDecrypted}}},
		{"passed through", "透传", "gray", model.CaptureFlow{Done: true, Error: "没有 SNI", Flags: []string{model.FlowPassthrough}}},
		{"pinned", "证书固定", "orange", model.CaptureFlow{Done: true, Error: "证书固定：此主机暂时跳过解密", Flags: []string{model.FlowPassthrough, model.FlowPinned}}},
	} {
		if text, kind := outcome(x.f, true); text != x.text || kind != x.kind {
			t.Errorf("%s: %q %s, want %q %s", x.name, text, kind, x.text, x.kind)
		}
	}

	api := &failingAPI{Fake: fake.NewInstant(), why: why}
	arg := ""
	e, _ := testEnv(api.Fake, &arg)
	e.API = api
	p := New(e)
	p.query = "down.example.com"
	tt := newTester(p.View, 1300, 800)
	if !tt.HasText("失败") {
		t.Fatalf("the row does not say it failed: %q", tt.Texts())
	}
	r, _ := tt.Find("失败")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(2 * time.Second)
	tt.Frame()
	if !tt.HasText(why) {
		t.Errorf("no reason on hover: %q", tt.Texts())
	}
}

// failingAPI has one more record, of a request that got no response.
type failingAPI struct {
	*fake.Fake
	why string
}

func (a *failingAPI) CaptureFlows() []model.CaptureFlow {
	return append(a.Fake.CaptureFlows(), model.CaptureFlow{ID: 99, Start: time.Now(), DurationMs: 30, Method: "GET", Scheme: "https",
		Host: "down.example.com", Port: 443, Path: "/x", Done: true, Error: a.why, Flags: []string{model.FlowDecrypted}})
}

// The ⋯ of a row is named apart from the page's.
func TestRowButtonName(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	tt := newTester(New(e).View, 1300, 800)
	page, rows := 0, 0
	for _, a := range tt.AccessAll() {
		switch a.Name {
		case i18n.T("更多"):
			page++
		case i18n.T("更多操作"):
			rows++
		}
	}
	if page != 1 || rows < 2 {
		t.Errorf("%d named 更多, %d 更多操作", page, rows)
	}
}

// TestALPNOfNone: a client that offers no protocol leaves no empty brackets.
func TestALPNOfNone(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	p := New(e)
	for offered, want := range map[string]string{"": "h2", "h2 http/1.1": "h2（客户端提供 h2, http/1.1）"} {
		d := model.CaptureFlowDetail{TLS: model.CaptureTLS{Version: "TLS 1.3", ALPN: "h2", ClientALPN: strings.Fields(offered)}}
		tt := ui.NewTester(func(c *ui.Context) { p.summary(c, d) }, 800, 600)
		if !slices.Contains(tt.Texts(), want) {
			t.Errorf("offered %q: no %q in %q", offered, want, tt.Texts())
		}
	}
}
