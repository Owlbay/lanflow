package capture

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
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

func TestListDetailAndMasking(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := ui.NewTester(p.View, 1300, 800)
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
	tt := ui.NewTester(p.View, 1300, 800)
	st := api.CaptureStatus()
	found := false
	for _, d := range st.Settings.Domains {
		found = found || d == "new.example.org"
	}
	if !found || !st.Enabled {
		t.Fatalf("add-host did not add and turn on: %+v %v", st.Settings.Domains, *toasts)
	}
	if !tt.HasText(StatusText(st)) {
		t.Fatalf("status text missing: %q", tt.Texts())
	}
	if err := tt.Click("关闭解密"); err != nil {
		t.Fatal(err)
	}
	if api.CaptureStatus().Enabled {
		t.Fatal("not turned off")
	}
}

// The figures of a row fit their columns (padded 10 on each side), and all
// the columns the minimum window (1000 less the sidebar's 200).
func TestColumnsFitFigures(t *testing.T) {
	texts := map[string]string{"time": "20:08:58", "method": "DELETE", "size": "1011.3 KB", "dur": "850 ms"}
	var sum float32
	view := func(c *ui.Context) {
		sum = 0
		for _, col := range fitColumns(c) {
			sum += max(col.Width, col.MinWidth)
			if s := texts[col.ID]; s != "" {
				if w, _ := c.MeasureText(0, ui.Span{Text: s}); w > col.Width-20 {
					t.Errorf("%s: %q takes %v of %v", col.ID, s, w, col.Width-20)
				}
			}
		}
	}
	ui.NewTester(view, 1000, 600)
	if sum > 800 {
		t.Errorf("columns take %v of 800", sum)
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
		tt := ui.NewTester(p.View, 1180, 780)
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
		tt := ui.NewTester(New(e).View, 1180, 1400)
		if err := tt.Click("选择…"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(kit.notes, ".app"); got != mac {
			t.Errorf("mac %v: note names .app: %v", mac, got)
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
	tt := ui.NewTester(p.View, 1300, 800)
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
	api.ClearCaptureFlows()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := ui.NewTester(p.View, 1300, 800)
	if !tt.HasText("slack.com") || !tt.HasText("未解密") {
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
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "已在解密选择中") || tt.HasText("解密此主机") {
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
	tt := ui.NewTester(p.View, 1300, 800)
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
	tt := ui.NewTester(p.View, 1300, 800)

	// Leftover root banner and cleanup confirm.
	if !tt.HasText("检测到 1 个旧版澜流根证书仍留在系统信任库中（之前安装的残留）。") || !tt.HasText("清理旧证书") {
		t.Fatalf("leftover banner missing: %q", tt.Texts())
	}
	if err := tt.Click("清理旧证书"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	if err := tt.Click("清除正文搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("api.github.com") {
		t.Fatalf("clearing body search should hide body-only matches again: %q", tt.Texts())
	}
}
