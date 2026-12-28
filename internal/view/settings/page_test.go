package settings

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

type rec struct {
	toasts, confirms []string
	arg              string
	confirmAccept    bool
}

// testKit is the basic kit with row descriptions shown and rows brought into
// view, as the shell's kit does.
type testKit struct{ env.Kit }

func (k testKit) Section(c *ui.Context, title, note string, body func()) {
	k.Kit.Section(c, title, note, func() {
		if note != "" {
			ui.Text(c, note)
		}
		if body != nil {
			body()
		}
	})
}

func (k testKit) Row(c *ui.Context, label, desc string, control func()) {
	row := ui.Row(c).Gap(10)
	env.Reveal(row, label)
	row.Children(func() {
		ui.Column(c).Children(func() {
			ui.Text(c, label)
			if desc != "" {
				ui.Text(c, desc).FontSize(11)
			}
		})
		ui.Spacer(c)
		if control != nil {
			control()
		}
	})
}

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{confirmAccept: true}
	e := &env.Env{API: f, Kit: testKit{env.Basic()}, Mac: true,
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { a := r.arg; r.arg = ""; return a },
		Toast:    func(m string, bad bool) { r.toasts = append(r.toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				r.toasts = append(r.toasts, err.Error())
			} else if ok != "" {
				r.toasts = append(r.toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) {
			r.confirms = append(r.confirms, title)
			if r.confirmAccept {
				onOK()
			}
		},
		Redraw: func() {},
	}
	return e, r
}

// clickRole clicks the center of the element assistive technology knows
// by role and name, for controls whose label text is also shown as text. One
// below the fold, which is elsewhere in every font, is scrolled to first.
func clickRole(t *testing.T, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	info, ok := tt.AccessByRole(role, name)
	for i := 0; i < 8 && ok && (info.Bounds.W <= 0 || info.Bounds.H <= 0); i++ { // Bounds is what shows of it
		size := tt.Image().Bounds()
		x, y, dy := float32(size.Dx())/2, float32(size.Dy())/2, float32(300)
		if info.Bounds.Y < y {
			dy = -dy
		}
		tt.Scroll(x, y, 0, dy)
		tt.Frame()
		info, ok = tt.AccessByRole(role, name)
	}
	if !ok {
		t.Fatalf("no %v named %q", role, name)
	}
	b := info.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
}

func TestGeneralSwitchesApplyAtOnce(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	if !tt.HasText("开机时启动") || !tt.HasText("Lanflow") {
		t.Fatalf("general tab: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleSwitch, "开机时启动")
	if !f.Settings().OpenAtLogin {
		t.Fatal("OpenAtLogin not saved")
	}
	clickRole(t, tt, ui.RoleSwitch, "开机时启动")
	if f.Settings().OpenAtLogin {
		t.Fatal("OpenAtLogin not cleared")
	}
	if len(r.toasts) != 0 {
		t.Fatalf("unexpected toasts: %q", r.toasts)
	}
}

// Starting as administrator is gone, whatever the settings of before say:
// no switch, no banner, no confirmation; 开机时启动 is what is left.
func TestGeneralWindowsNoRunAsAdmin(t *testing.T) {
	f := fake.NewInstant()
	s := f.Settings()
	s.RunAsAdmin = true
	if err := f.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	e, r := testEnv(f)
	e.Mac = false
	e.Windows = true
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	for _, gone := range []string{"默认使用管理员启动", "以管理员身份重启", "以管理员权限启动，无需每次确认 UAC", "当前不是管理员身份，重启后生效。"} {
		if tt.HasText(gone) {
			t.Fatalf("%q still shows: %q", gone, tt.Texts())
		}
	}
	clickRole(t, tt, ui.RoleSwitch, "开机时启动")
	if !f.Settings().OpenAtLogin || len(r.confirms) != 0 {
		t.Fatalf("OpenAtLogin %v, confirms %q", f.Settings().OpenAtLogin, r.confirms)
	}
}

func TestPortErrorKeepsOldValue(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	if err := tt.Click("代理"); err != nil {
		t.Fatal(err)
	}
	clickRole(t, tt, ui.RoleTextField, "代理端口")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("7891")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("端口 7891 已被其他程序占用") {
		t.Fatalf("port error missing: %q", tt.Texts())
	}
	if f.Settings().MixedPort != 7890 {
		t.Fatalf("port changed to %d", f.Settings().MixedPort)
	}
	if p.port.text != "7891" {
		t.Fatalf("the tried value should stay in the field, got %q", p.port.text)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("70000")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("端口须为 1–65535 之间的数字") {
		t.Fatalf("range error missing: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("7895")
	tt.Key(0, ui.KeyEnter)
	if f.Settings().MixedPort != 7895 || p.portErr != "" {
		t.Fatalf("port not saved: %d, err %q", f.Settings().MixedPort, p.portErr)
	}
	tt.Frame()
	if len(r.toasts) != 0 { // the field shows it
		t.Fatalf("toasts: %q", r.toasts)
	}
}

func TestTUNHelperFlow(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	if err := tt.Click("TUN"); err != nil {
		t.Fatal(err)
	}
	clickRole(t, tt, ui.RoleSwitch, "TUN 模式（增强模式）")
	if len(r.confirms) != 1 || r.confirms[0] != "安装权限组件" {
		t.Fatalf("confirms: %q", r.confirms)
	}
	if !f.TUNHelperInstalled() || !f.Status().TUN {
		t.Fatalf("helper installed=%v TUN=%v", f.TUNHelperInstalled(), f.Status().TUN)
	}
	clickRole(t, tt, ui.RoleSwitch, "TUN 模式（增强模式）")
	if f.Status().TUN {
		t.Fatal("TUN should be off")
	}
	if len(r.toasts) != 0 { // the switch shows it
		t.Fatalf("toasts: %q", r.toasts)
	}
}

// tunAPI is a Fake whose SetTUN fails with err.
type tunAPI struct {
	*fake.Fake
	err error
}

func (a *tunAPI) SetTUN(on bool) error {
	if a.err != nil {
		return a.err
	}
	return a.Fake.SetTUN(on)
}

// newTUN is 设置 › TUN with its jobs held back until finish runs them.
func newTUN(t *testing.T, api *tunAPI) (r *rec, tt *ui.Tester, started *int, finish func()) {
	t.Helper()
	e, r := testEnv(api.Fake)
	e.API = api
	var jobs []func()
	started = new(int)
	e.RunThen = func(job func() error, done func(error)) {
		if job == nil {
			done(nil)
			return
		}
		*started++
		jobs = append(jobs, func() { done(job()) })
	}
	tt = ui.NewTester(New(e).View, 1000, 800)
	if err := tt.Click("TUN"); err != nil {
		t.Fatal(err)
	}
	finish = func() {
		held := jobs
		jobs = nil
		for _, job := range held {
			job()
		}
		tt.Frame()
	}
	finish() // what opening the page started
	*started = 0
	return r, tt, started, finish
}

// TestTUNOnItsWay: until the outcome is there the switch of TUN is in its
// middle, says what it does and takes no click.
func TestTUNOnItsWay(t *testing.T) {
	const label, desc = "TUN 模式（增强模式）", "接管所有应用的流量"
	api := &tunAPI{Fake: fake.NewInstant()}
	if err := api.Fake.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	r, tt, started, finish := newTUN(t, api)
	turn := func(note string) {
		t.Helper()
		*started = 0
		was := api.Status().TUN
		for range 3 {
			clickRole(t, tt, ui.RoleSwitch, label)
		}
		if *started != 1 || api.Status().TUN != was {
			t.Fatalf("three clicks started %d jobs, TUN %v", *started, api.Status().TUN)
		}
		if info, _ := tt.AccessByRole(ui.RoleSwitch, label); info.Value != note || info.Disabled {
			t.Errorf("the switch on its way: %+v", info)
		}
		if !tt.HasText(note) || tt.HasText(desc) {
			t.Errorf("no %q in place of the description: %q", note, tt.Texts())
		}
		finish()
		if tt.HasText(note) || !tt.HasText(desc) {
			t.Errorf("after the outcome: %q", tt.Texts())
		}
	}
	turn("正在开启…")
	if !api.Status().TUN || len(r.toasts) != 0 {
		t.Fatalf("TUN %v, toasts %q", api.Status().TUN, r.toasts)
	}
	turn("正在关闭…")
	if api.Status().TUN || len(r.toasts) != 0 {
		t.Fatalf("TUN %v, toasts %q", api.Status().TUN, r.toasts)
	}

	// A failure is told, and the switch can be tried again.
	api.err = errors.New("另一个 TUN 正在运行")
	turn("正在开启…")
	if api.Status().TUN || len(r.toasts) != 1 || r.toasts[0] != "TUN 模式未开启" {
		t.Fatalf("TUN %v, toasts %q", api.Status().TUN, r.toasts)
	}
	api.err = nil
	turn("正在开启…")
	if !api.Status().TUN {
		t.Fatal("TUN not on after another try")
	}
}

// TestTUNInstallOnItsWay: a no to the installation leaves the switch off and
// says nothing; a yes has it on its way until TUN runs.
func TestTUNInstallOnItsWay(t *testing.T) {
	const label = "TUN 模式（增强模式）"
	api := &tunAPI{Fake: fake.NewInstant()}
	r, tt, _, finish := newTUN(t, api)
	if !tt.HasText("首次开启需安装权限组件") {
		t.Fatalf("nothing about the helper: %q", tt.Texts())
	}
	r.confirmAccept = false
	clickRole(t, tt, ui.RoleSwitch, label)
	finish() // which finds the helper missing
	if !slices.Equal(r.confirms, []string{"安装权限组件"}) || tt.HasText("正在开启…") || api.Status().TUN || len(r.toasts) != 0 {
		t.Fatalf("refused: confirms %q, toasts %q: %q", r.confirms, r.toasts, tt.Texts())
	}
	r.confirmAccept = true
	clickRole(t, tt, ui.RoleSwitch, label)
	for range 3 { // finds it missing, installs it, and turns TUN on
		if !tt.HasText("正在开启…") || api.Status().TUN {
			t.Fatalf("on its way: TUN %v: %q", api.Status().TUN, tt.Texts())
		}
		finish()
	}
	if !api.Status().TUN || tt.HasText("正在开启…") || !tt.HasText("接管所有应用的流量") || len(r.confirms) != 2 || len(r.toasts) != 0 {
		t.Fatalf("installed: TUN %v, confirms %q, toasts %q: %q", api.Status().TUN, r.confirms, r.toasts, tt.Texts())
	}
}

// TestTUNReinstallOnItsWay: 重新安装… runs once, however often it is clicked,
// and brings TUN back. With TUN off there is no banner.
func TestTUNReinstallOnItsWay(t *testing.T) {
	api := &tunAPI{Fake: fake.NewInstant()}
	api.Fake.SetHelperStale()
	r, tt, started, finish := newTUN(t, api)
	if tt.HasText("重新安装…") || !tt.HasText("需要重新安装权限组件") {
		t.Fatalf("TUN off: %q", tt.Texts())
	}
	set := api.Settings()
	set.TUN = true
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second) // the banner opens
	for range 2 {
		clickRole(t, tt, ui.RoleButton, "重新安装…")
	}
	clickRole(t, tt, ui.RoleSwitch, "TUN 模式（增强模式）")
	if *started != 1 || !tt.HasText("正在开启…") {
		t.Fatalf("%d jobs: %q", *started, tt.Texts())
	}
	for range 3 {
		finish()
	}
	tt.Advance(time.Second) // the banner closes
	if !slices.Equal(r.confirms, []string{"重新安装权限组件"}) || !api.Status().TUN || tt.HasText("重新安装…") || tt.HasText("正在开启…") || len(r.toasts) != 0 {
		t.Fatalf("confirms %q, TUN %v, toasts %q: %q", r.confirms, api.Status().TUN, r.toasts, tt.Texts())
	}
}

func TestDNSFollowTakeOverApply(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("DNS"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("以下内容只读，来自订阅「我的机场」。") || tt.HasText("有未应用的更改") {
		t.Fatalf("follow state: %q", tt.Texts())
	}
	if err := tt.Click("由 Lanflow 接管"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // the banner closes
	if tt.HasText("以下内容只读，来自订阅「我的机场」。") || !tt.HasText("使用推荐设置") || !tt.HasText("有未应用的更改") {
		t.Fatalf("take-over state: %q", tt.Texts())
	}
	if err := tt.Click("使用推荐设置"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.dns.ns, "alidns") || len(p.dns.policy) != 2 {
		t.Fatalf("recommended settings not filled: %+v", p.dns)
	}
	if err := tt.Click("应用"); err != nil {
		t.Fatal(err)
	}
	d := f.Settings().DNS
	if !d.TakeOver || len(d.Policy) != 2 || !d.RespectRules || d.EnhancedMode != "fake-ip" {
		t.Fatalf("applied DNS: %+v", d)
	}
	tt.Frame()
	if tt.HasText("有未应用的更改") || p.dnsDirty() {
		t.Fatal("apply bar should go after applying")
	}

	// 放弃 reverts edits.
	if err := tt.Click("跟随订阅"); err != nil {
		t.Fatal(err)
	}
	if !p.dnsDirty() {
		t.Fatal("switching back should be a pending change")
	}
	if err := tt.Click("放弃"); err != nil {
		t.Fatal(err)
	}
	if p.dnsDirty() || !p.dns.takeOver {
		t.Fatal("放弃 should restore the applied settings")
	}
}

func TestSwitchingTabsWithUnappliedChangesAsks(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("嗅探"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("由 Lanflow 接管"); err != nil {
		t.Fatal(err)
	}
	if !p.snfDirty() || !tt.HasText("有未应用的更改") {
		t.Fatal("sniffer form should be dirty")
	}
	r.confirmAccept = false
	if err := tt.Click("常规"); err != nil {
		t.Fatal(err)
	}
	if len(r.confirms) != 1 || r.confirms[0] != "放弃未应用的更改？" || p.Tab() != "sniffer" {
		t.Fatalf("confirms %q, tab %q", r.confirms, p.Tab())
	}
	r.confirmAccept = true
	if err := tt.Click("常规"); err != nil {
		t.Fatal(err)
	}
	if p.Tab() != "general" || p.snfDirty() {
		t.Fatalf("after accepting: tab %q dirty %v", p.Tab(), p.snfDirty())
	}
	// Applying the sniffer form works too.
	if err := tt.Click("嗅探"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("由 Lanflow 接管"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用"); err != nil {
		t.Fatal(err)
	}
	if s := f.Settings().Sniffer; !s.TakeOver || !s.Enable || s.HTTPPorts != "80, 8080-8880" {
		t.Fatalf("applied sniffer: %+v", s)
	}
}

func TestOverrideEditorSaveError(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("覆写"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("3 行有效内容") || !tt.HasText("我的机场") || !tt.HasText("运行时配置") {
		t.Fatalf("override tab: %q", tt.Texts())
	}
	if err := tt.Click("编辑…"); err != nil {
		t.Fatal(err)
	}
	if !p.ov.open || p.ov.key != "global" || !tt.HasText("编辑全局覆写") {
		t.Fatalf("editor: open=%v key=%q", p.ov.open, p.ov.key)
	}
	p.SetOverrideText("rules:\n\t- DOMAIN,a.com,DIRECT\n")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !p.ov.open || !tt.HasText("YAML 不允许使用 Tab 缩进") {
		t.Fatalf("tab error: open=%v texts=%q", p.ov.open, tt.Texts())
	}
	if f.Overrides().Global == "rules:\n\t- DOMAIN,a.com,DIRECT\n" {
		t.Fatal("a rejected override must not be saved")
	}
	// 预览差异 shows the preview, then a valid save closes the dialog.
	if err := tt.Click("预览差异"); err != nil {
		t.Fatal(err)
	}
	if !p.ov.showDiff || p.ov.diff == nil || !tt.HasText("预览差异") {
		t.Fatal("diff view did not show")
	}
	tt.Advance(time.Second) // the layer slid in and takes clicks
	tt.Frame()
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	p.SetOverrideText("log-level: warning\n")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if p.ov.open || f.Overrides().Global != "log-level: warning\n" {
		t.Fatalf("save: open=%v global=%q", p.ov.open, f.Overrides().Global)
	}
	tt.Frame()
	if len(r.toasts) != 0 { // the row shows it
		t.Fatalf("toasts: %q", r.toasts)
	}
	if !tt.HasText("1 行有效内容") {
		t.Fatalf("line count not updated: %q", tt.Texts())
	}

	// 运行时配置 lists lines with their sources.
	if err := tt.Click("查看…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("mixed-port: 7890") || !tt.HasText("自定义规则") || !tt.HasText("全局覆写") {
		t.Fatalf("runtime config: %q", tt.Texts())
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "mixed-port: 7890\nmode: rule\n") {
		t.Fatalf("clipboard: %q", tt.Clipboard())
	}
}

// TestOverrideEditorScriptType switches an entry between YAML and a script:
// the template fills an empty editor, a script that does not compile shows its
// error inline, and a valid one saves with its type (docs/design.md §6.9).
func TestOverrideEditorScriptType(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("覆写"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("编辑…"); err != nil {
		t.Fatal(err)
	}
	if p.ov.typ != model.OverrideYAML || !tt.HasText("覆写类型") {
		t.Fatalf("a YAML entry opens as YAML: %q", p.ov.typ)
	}
	// 类型 → JavaScript fills an empty editor with the template.
	p.SetOverrideText("")
	tt.Frame()
	if err := tt.Click("JavaScript"); err != nil {
		t.Fatal(err)
	}
	if p.ov.typ != model.OverrideJS || !strings.Contains(p.OverrideText(), "function main(config, profileName)") {
		t.Fatalf("switch: type=%q text=%q", p.ov.typ, p.OverrideText())
	}
	// A script that does not compile is reported inline and saves nothing.
	p.SetOverrideText("function main( {")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !p.ov.open || p.ov.err == "" || f.Overrides().List[0].Type == model.OverrideJS {
		t.Fatalf("bad script: open=%v err=%q list=%+v", p.ov.open, p.ov.err, f.Overrides().List)
	}
	// A valid script saves as a script.
	text := "function main(config, profileName) {\n  config.mode = 'global';\n  return config;\n}\n"
	p.SetOverrideText(text)
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	o := f.Overrides().List[0]
	if p.ov.open || o.Type != model.OverrideJS || o.Text != text {
		t.Fatalf("save: open=%v entry=%+v", p.ov.open, o)
	}
	if len(r.toasts) != 0 {
		t.Fatalf("toasts: %q", r.toasts)
	}
	// Reopening shows it as a script; 类型 back to YAML keeps the text, so
	// nothing typed is lost by a switch.
	if err := tt.Click("编辑…"); err != nil {
		t.Fatal(err)
	}
	if p.ov.typ != model.OverrideJS {
		t.Fatalf("reopen: type=%q", p.ov.typ)
	}
	if err := tt.Click("YAML"); err != nil {
		t.Fatal(err)
	}
	if p.ov.typ != model.OverrideYAML || p.OverrideText() != text {
		t.Fatalf("switch back: type=%q text=%q", p.ov.typ, p.OverrideText())
	}
}

func TestNavigationArgOpensOverride(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	r.arg = "override:s2"
	tt := ui.NewTester(p.View, 1000, 900)
	if p.Tab() != "override" || !p.ov.open || p.ov.key != "s2" || !tt.HasText("编辑覆写 · 备用机场") {
		t.Fatalf("arg handling: tab=%q open=%v key=%q", p.Tab(), p.ov.open, p.ov.key)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	r.arg = "kernel"
	tt.Frame()
	if p.Tab() != "kernel" || !tt.HasText("Mihomo 版本") || !tt.HasText("外部资源") || !tt.HasText("v1.19.33") {
		t.Fatalf("kernel tab: %q", tt.Texts())
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// the fake's stable channel has v1.19.34 while v1.19.33 runs: the row
	// says so, with no notification beside it
	if len(r.toasts) != 0 {
		t.Fatalf("toasts: %q", r.toasts)
	}
	tt.Frame()
	if !tt.HasText("有新版本 v1.19.34") || !tt.HasText("更新到 v1.19.34") {
		t.Fatalf("update button missing: %q", tt.Texts())
	}
	// The kernel tab is taller than the window with Windows' fonts.
	scrollTo(t, tt, "DAT")
	if err := tt.Click("DAT"); err != nil {
		t.Fatal(err)
	}
	if f.Settings().Geo.Mode != "dat" {
		t.Fatalf("geo mode: %q", f.Settings().Geo.Mode)
	}
}

// TestGlobalShortcutRecorder checks the 全局快捷键 row: the recorder takes
// the next combination, 恢复默认 and 清除 work, and a shortcut the system
// refuses leaves the old one in place with the error under the row.
func TestGlobalShortcutRecorder(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	var registered []string
	refuse := false
	e.SetGlobalShortcut = func(acc string) error {
		if refuse {
			return errors.New("无法注册快捷键 ⌥⌘P：可能已被其他应用占用。仍使用原来的快捷键 ⇧⌘S。")
		}
		registered = append(registered, acc)
		return nil
	}
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if !tt.HasText("⇧⌘S") {
		t.Fatalf("default shortcut not shown: %q", tt.Texts())
	}
	// Record ⌥⌘P.
	clickRole(t, tt, ui.RoleButton, "开关系统代理") // the system-proxy row of the shortcut list
	tt.Frame()
	if !tt.HasText("按下组合键…") {
		t.Fatalf("recorder not focused: %q", tt.Texts())
	}
	tt.Key(ui.Super|ui.Alt, ui.KeyP)
	tt.Frame()
	if got := f.Settings().GlobalShortcut; got != "CmdOrCtrl+Alt+P" {
		t.Fatalf("saved shortcut = %q", got)
	}
	if len(registered) != 1 || registered[0] != "CmdOrCtrl+Alt+P" {
		t.Fatalf("registered = %q", registered)
	}
	if len(r.toasts) != 0 { // the row shows it
		t.Fatalf("toasts = %q", r.toasts)
	}
	// Shift alone is refused before anything is registered.
	tt.Key(ui.Shift, ui.KeyQ)
	tt.Frame()
	if !tt.HasText("快捷键至少要包含 ⌘ / Ctrl / Alt 之一") || f.Settings().GlobalShortcut != "CmdOrCtrl+Alt+P" {
		t.Fatalf("shift-only: %q %q", f.Settings().GlobalShortcut, tt.Texts())
	}
	// The system refuses the keys: the old shortcut stays, the error shows.
	refuse = true
	tt.Key(ui.Super|ui.Shift, ui.KeyQ)
	tt.Frame()
	if f.Settings().GlobalShortcut != "CmdOrCtrl+Alt+P" {
		t.Fatalf("refused shortcut was saved: %q", f.Settings().GlobalShortcut)
	}
	if !tt.HasText("无法注册快捷键 ⌥⌘P：可能已被其他应用占用。仍使用原来的快捷键 ⇧⌘S。") {
		t.Fatalf("error not shown: %q", tt.Texts())
	}
	refuse = false
	// 恢复默认, then 清除.
	tt.SetFocused(false)
	tt.SetFocused(true)
	tt.Frame()
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatalf("恢复默认: %v (%q)", err, tt.Texts())
	}
	tt.Frame()
	if f.Settings().GlobalShortcut != "CmdOrCtrl+Shift+S" || tt.HasText("无法注册快捷键") {
		t.Fatalf("after 恢复默认: %q %q", f.Settings().GlobalShortcut, tt.Texts())
	}
	if err := tt.Click("清除"); err != nil {
		t.Fatalf("清除: %v", err)
	}
	tt.Frame()
	if f.Settings().GlobalShortcut != "" || !tt.HasText("未设置") || tt.HasText("清除") {
		t.Fatalf("after 清除: %q %q", f.Settings().GlobalShortcut, tt.Texts())
	}
	if registered[len(registered)-1] != "" {
		t.Fatalf("clearing must unregister: %q", registered)
	}
}

type fakeUpdater struct {
	enabled bool
	up      *fakeUpdate // nil = up to date
	err     error
	checks  int
}

func (u *fakeUpdater) Enabled() bool { return u.enabled }
func (u *fakeUpdater) Check(context.Context) (Update, error) {
	u.checks++
	if u.err != nil {
		return nil, u.err
	}
	if u.up == nil {
		return nil, nil
	}
	return u.up, nil
}

type fakeUpdate struct {
	version    string
	notes      string
	installErr error
	installs   int
	midway     func() // called halfway through Install, if set
}

func (u *fakeUpdate) Version() string { return u.version }
func (u *fakeUpdate) Notes() string   { return u.notes }
func (u *fakeUpdate) Install(_ context.Context, progress func(done, total int64)) error {
	u.installs++
	progress(50, 100)
	if u.midway != nil {
		u.midway()
	}
	progress(100, 100)
	return u.installErr
}

// TestUpdateInfoNotes checks UpdateInfo carries the found version, its
// notes and the download state, and that 关于 offers 查看更新内容 only
// once the shell set what it does.
func TestUpdateInfoNotes(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	if got := p.UpdateInfo(); got != (UpdateInfo{}) {
		t.Fatalf("before a check: %+v", got)
	}
	up := &fakeUpdate{version: "0.2.0", notes: "### 新增功能\n- 更新内容弹窗"}
	relaunched := 0
	p.SetUpdater(&fakeUpdater{enabled: true, up: up}, func() { relaunched++ })
	p.CheckAppUpdate(true, nil)
	info := p.UpdateInfo()
	if info.Version != "0.2.0" || info.Notes != up.notes || info.Installing || info.Installed {
		t.Fatalf("after the check: %+v", info)
	}

	var mid UpdateInfo
	up.midway = func() { mid = p.UpdateInfo() }
	p.InstallAppUpdate()
	if !mid.Installing || mid.Done != 50 || mid.Total != 100 || mid.Installed {
		t.Fatalf("while downloading: %+v", mid)
	}
	info = p.UpdateInfo()
	if info.Installing || !info.Installed || info.Done != 100 || info.Total != 100 || info.Err != "" || info.Version != "0.2.0" {
		t.Fatalf("after the download: %+v", info)
	}
	p.RelaunchForUpdate()
	if relaunched != 2 { // once after the install, once for the call
		t.Fatalf("relaunched = %d", relaunched)
	}

	// A failed download keeps the version and reports the error.
	p2 := New(e)
	p2.SetUpdater(&fakeUpdater{enabled: true, up: &fakeUpdate{version: "0.3.0", installErr: errors.New("signature mismatch")}}, nil)
	p2.CheckAppUpdate(true, nil)
	p2.InstallAppUpdate()
	if info := p2.UpdateInfo(); info.Version != "0.3.0" || info.Installed || info.Installing || !strings.Contains(info.Err, "signature mismatch") {
		t.Fatalf("failed download: %+v", info)
	}

	// 查看更新内容 in 关于, desktop.
	p3 := New(e)
	p3.tab = tabAbout
	p3.SetUpdater(&fakeUpdater{enabled: true, up: &fakeUpdate{version: "0.4.0"}}, nil)
	tt := ui.NewTester(p3.View, 1000, 1600)
	p3.CheckAppUpdate(true, nil)
	tt.Frame()
	if !tt.HasText("下载并重启") || tt.HasText("查看更新内容") {
		t.Fatalf("without SetShowUpdateNotes: %q", tt.Texts())
	}
	shown := 0
	p3.SetShowUpdateNotes(func() { shown++ })
	tt.Frame()
	if err := tt.Click("查看更新内容"); err != nil {
		t.Fatalf("查看更新内容: %v %q", err, tt.Texts())
	}
	if shown != 1 {
		t.Fatalf("shown = %d", shown)
	}

	// 查看更新内容 in 关于, Android phone.
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	pe, _ := testEnv(f)
	pe.SetForm(env.FormPhone)
	p4 := New(pe)
	p4.tab = tabAbout
	p4.SetUpdater(&fakeUpdater{enabled: true, up: &fakeUpdate{version: "0.4.0"}}, nil)
	phoneShown := 0
	p4.SetShowUpdateNotes(func() { phoneShown++ })
	tt4 := ui.NewTester(p4.View, 390, 2200)
	if tt4.HasText("查看更新内容") {
		t.Fatalf("phone shows 查看更新内容 before a version is found: %q", tt4.Texts())
	}
	p4.CheckAppUpdate(true, nil)
	tt4.Frame()
	if err := tt4.Click("查看更新内容"); err != nil {
		t.Fatalf("phone 查看更新内容: %v %q", err, tt4.Texts())
	}
	if phoneShown != 1 {
		t.Fatalf("phone shown = %d", phoneShown)
	}
}

func TestReleasePageURL(t *testing.T) {
	const want = "https://github.com/Owlbay/lanflow/releases/tag/v0.1.38"
	for _, v := range []string{"0.1.38", "v0.1.38"} {
		if got := ReleasePageURL(v); got != want {
			t.Errorf("ReleasePageURL(%q) = %q, want %q", v, got, want)
		}
	}
}

// TestAppUpdateDisabledState checks a build without an update source shows
// a calm disabled row instead of errors.
func TestAppUpdateDisabledState(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabAbout
	p.SetUpdater(&fakeUpdater{enabled: false}, func() { t.Fatal("relaunched") })
	tt := ui.NewTester(p.View, 1000, 900)
	if !tt.HasText("此版本未配置更新源") || !tt.HasText("检查更新") {
		t.Fatalf("disabled state missing: %q", tt.Texts())
	}
	if tt.HasText("自动检查更新") {
		t.Fatal("the auto-check switch is pointless without a source")
	}
	if err := tt.Click("检查更新"); err == nil && len(r.toasts) > 0 {
		t.Fatalf("a disabled button must do nothing: %q", r.toasts)
	}
	if p.UpdatesEnabled() {
		t.Fatal("UpdatesEnabled should follow the updater")
	}
}

// TestAppUpdateFlow checks 检查更新 → 下载并重启 with progress and relaunch,
// the up-to-date and failure outcomes, and the background check.
func TestAppUpdateFlow(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	fu := &fakeUpdater{enabled: true}
	relaunched := 0
	p.tab = tabAbout
	p.SetUpdater(fu, func() { relaunched++ })
	tt := ui.NewTester(p.View, 1000, 1600)
	if !tt.HasText("每天启动时检查一次") || !tt.HasText("自动检查更新") {
		t.Fatalf("enabled state missing: %q", tt.Texts())
	}

	// Up to date.
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if fu.checks != 1 || len(r.toasts) != 1 || r.toasts[0] != "已是最新版本" {
		t.Fatalf("up to date: checks=%d toasts=%q", fu.checks, r.toasts)
	}

	// Failure: a card says so, nothing else changes.
	var said []env.Note
	e.Notify = func(n env.Note) { said = append(said, n) }
	fu.err = errors.New("dial tcp: timeout")
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(said) != 1 || said[0].Level != env.Attention || said[0].Title != "没能检查更新" ||
		said[0].Detail != "当前版本不受影响，可稍后再试。" || said[0].Raw != "dial tcp: timeout" || len(r.toasts) != 1 {
		t.Fatalf("failure: %+v, toasts %q", said, r.toasts)
	}
	fu.err, e.Notify = nil, nil

	// A newer version: 下载并重启 installs with progress and relaunches.
	up := &fakeUpdate{version: "0.2.0"}
	fu.up = up
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("有新版本 0.2.0，当前为 "+AppVersion()) || !tt.HasText("下载并重启") {
		t.Fatalf("found state missing: %q", tt.Texts())
	}
	if err := tt.Click("下载并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if up.installs != 1 || relaunched != 1 {
		t.Fatalf("installs=%d relaunched=%d", up.installs, relaunched)
	}
	if !tt.HasText("新版本已下载，重新打开 Lanflow 后生效") || !tt.HasText("重新启动") {
		t.Fatalf("installed state missing: %q", tt.Texts())
	}
	if err := tt.Click("重新启动"); err != nil {
		t.Fatal(err)
	}
	if relaunched != 2 {
		t.Fatalf("relaunched = %d", relaunched)
	}

	// Install failure keeps the app and says so.
	p2 := New(e)
	bad := &fakeUpdate{version: "0.3.0", installErr: errors.New("signature mismatch")}
	p2.tab = tabAbout
	p2.SetUpdater(&fakeUpdater{enabled: true, up: bad}, func() { t.Fatal("relaunched after a failed install") })
	tt2 := ui.NewTester(p2.View, 1000, 1500)
	if err := tt2.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if err := tt2.Click("下载并重启"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if !tt2.HasText("更新失败：signature mismatch。当前版本不受影响。") || !tt2.HasText("下载并重启") {
		t.Fatalf("install failure: %q", tt2.Texts())
	}

	// A quiet check only reports a found version through the callback.
	p3 := New(e)
	p3.SetUpdater(&fakeUpdater{enabled: true, up: &fakeUpdate{version: "0.4.0"}}, nil)
	before := len(r.toasts)
	var found string
	p3.CheckAppUpdate(true, func(v string) { found = v })
	if found != "0.4.0" || len(r.toasts) != before {
		t.Fatalf("quiet check: found=%q toasts=%q", found, r.toasts[before:])
	}
	p4 := New(e)
	p4.SetUpdater(&fakeUpdater{enabled: true, err: errors.New("offline")}, nil)
	p4.CheckAppUpdate(true, func(string) { t.Fatal("found on error") })
	if len(r.toasts) != before {
		t.Fatalf("quiet failure must stay quiet: %q", r.toasts[before:])
	}

	// The auto-check switch is stored inverted.
	clickRole(t, tt, ui.RoleSwitch, "自动检查更新")
	tt.Frame()
	if !f.Settings().DisableUpdateCheck {
		t.Fatal("the switch must store DisableUpdateCheck")
	}
}

// scrollTo scrolls the page until text is inside the window, so a click
// does not depend on the platform's font metrics.
func scrollTo(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	h := tt.Image().Bounds().Dy()
	for i := 0; i < 8; i++ {
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("find %q: %q", text, tt.Texts())
		}
		if r.Y >= 0 && r.Y+r.H <= float32(h)-20 {
			return
		}
		tt.Scroll(r.X, float32(h)/2, 0, 300)
		tt.Frame()
	}
}

// TestAppUpdateUpToDate checks the SetOnUpToDate callback runs once for a
// check, quiet or manual, that finds no newer version, without the page's
// lock held, and not for a failed check or one that finds a version.
func TestAppUpdateUpToDate(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	fu := &fakeUpdater{enabled: true}
	p.SetUpdater(fu, nil)
	calls := 0
	p.SetOnUpToDate(func() {
		calls++
		_ = p.UpdateInfo() // takes p.mu: deadlocks if the lock is still held
	})

	p.CheckAppUpdate(true, func(string) { t.Fatal("found without a newer version") })
	if calls != 1 {
		t.Fatalf("quiet up-to-date check: calls = %d", calls)
	}
	p.CheckAppUpdate(false, nil)
	if calls != 2 {
		t.Fatalf("manual up-to-date check: calls = %d", calls)
	}

	fu.err = errors.New("offline")
	p.CheckAppUpdate(true, nil)
	p.CheckAppUpdate(false, nil)
	fu.err = mygo.ErrUpdatesDisabled
	p.CheckAppUpdate(false, nil)
	if calls != 2 {
		t.Fatalf("failed checks must not call it: calls = %d", calls)
	}
	fu.err = nil

	fu.up = &fakeUpdate{version: "0.2.0"}
	p.CheckAppUpdate(true, nil)
	p.CheckAppUpdate(false, nil)
	if calls != 2 || p.UpdateInfo().Version != "0.2.0" {
		t.Fatalf("a found version must not call it: calls = %d, %+v", calls, p.UpdateInfo())
	}
	if fu.checks != 7 {
		t.Fatalf("checks = %d, want 7", fu.checks)
	}

	// Without a callback an up-to-date check works as before.
	p2 := New(e)
	p2.SetUpdater(&fakeUpdater{enabled: true}, nil)
	p2.CheckAppUpdate(true, nil)
	if p2.UpdateInfo().Version != "" {
		t.Fatalf("no callback: %+v", p2.UpdateInfo())
	}
}

// TestLanguageMenu: 语言 offers i18n.Languages, each named in itself, and
// stores the code of the one chosen.
func TestLanguageMenu(t *testing.T) {
	shipped := i18n.Languages
	t.Cleanup(func() { i18n.Languages = shipped; i18n.SetLang(i18n.ZH) }) // a choice shows at once
	i18n.Languages = []string{i18n.ZH, i18n.EN, i18n.JA, i18n.KO}
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 2000)
	tt.Frame()
	for _, c := range []struct{ shown, choose, code string }{
		{"简体中文", "日本語", i18n.JA}, {"日本語", "한국어", i18n.KO}, {"한국어", "English", i18n.EN},
	} {
		if err := tt.Click(c.shown); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got, want := tt.Menu(), []string{"简体中文", "English", "日本語", "한국어"}; !slices.Equal(got, want) {
			t.Fatalf("menu %q, want %q", got, want)
		}
		if err := tt.ChooseMenuItem(c.choose); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := f.Settings().Language; got != c.code {
			t.Fatalf("%s stored as %q, want %q", c.choose, got, c.code)
		}
	}
}

// 开机时启动 turned off in the system is said so, with the way there, in
// place of a switch that would claim otherwise.
func TestGeneralLoginItemOffInSystemSettings(t *testing.T) {
	f := fake.NewInstant()
	s := f.Settings()
	s.OpenAtLogin = true
	if err := f.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	f.SetPermission(perm.LoginItem, perm.Blocked, false)
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	if !tt.HasText("已在系统设置里关闭") || !tt.HasText("打开系统设置") {
		t.Fatalf("general tab: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "开机时启动"); ok {
		t.Fatal("a switch still claims Lanflow starts at login")
	}

	f.SetPermission(perm.LoginItem, perm.Allowed, false)
	tt.Frame()
	if tt.HasText("已在系统设置里关闭") {
		t.Fatalf("still says off: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleSwitch, "开机时启动")
	if f.Settings().OpenAtLogin {
		t.Fatal("OpenAtLogin not cleared")
	}
}

// On Wayland a shortcut the desktop has not confirmed waits for a click,
// told that the desktop will ask; what it declined is said, with a retry.
func TestGeneralWaylandShortcuts(t *testing.T) {
	const ask = "桌面会让你确认这个快捷键。"
	wayland := perm.Wayland
	perm.Wayland = func() bool { return true }
	t.Cleanup(func() { perm.Wayland = wayland })
	f := fake.NewInstant()
	s := f.Settings()
	s.GlobalShortcut = ""
	s = s.WithShortcut(model.ShortcutTUN, "CmdOrCtrl+Alt+T").WithShortcut(model.ShortcutWindow, "CmdOrCtrl+Alt+L")
	if err := f.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	confirm := func(action, acc string) {
		t.Helper()
		if err := f.UpdateUIState(func(u *model.UIState) {
			if u.ShortcutsConfirmed == nil {
				u.ShortcutsConfirmed = map[string]string{}
			}
			u.ShortcutsConfirmed[action] = acc
		}); err != nil {
			t.Fatal(err)
		}
	}
	confirm(model.ShortcutWindow, "CmdOrCtrl+Alt+L")
	e, _ := testEnv(f)
	e.Mac, e.Linux = false, true
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 1600)
	f.SetPermission(perm.Shortcuts, perm.NotAsked, false)
	tt.Frame()
	if !tt.HasText(ask) {
		t.Fatalf("general tab: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleButton, "启用") // through 授权, as 重试
	tt.Frame()
	given := func() bool {
		return slices.ContainsFunc(f.Permissions(), func(p app.PermissionStatus) bool { return p.ID == perm.Shortcuts && p.State == perm.Allowed })
	}
	for i := 0; !given() && i < 500; i++ {
		time.Sleep(2 * time.Millisecond)
	}
	if !given() {
		t.Fatal("not asked for")
	}
	f.SetPermission(perm.Shortcuts, perm.Denied, false)
	tt.Frame()
	if !tt.HasText("没有启用") || !tt.HasText("重试") {
		t.Fatalf("declined: %q", tt.Texts())
	}
	// Turned down, and the page opened again: still said.
	tt = ui.NewTester(New(e).View, 1000, 1600)
	tt.Frame()
	if !tt.HasText("没有启用") || !tt.HasText("重试") {
		t.Fatalf("opened again: %q", tt.Texts())
	}
	confirm(model.ShortcutTUN, "CmdOrCtrl+Alt+T")
	f.SetPermission(perm.Shortcuts, perm.Allowed, false)
	tt.Frame()
	if tt.HasText(ask) || tt.HasText("启用快捷键") {
		t.Fatalf("all confirmed: %q", tt.Texts())
	}
}

// Nothing of 授权 leads to a page of the system settings there is none of.
func TestPermissionWithoutSettingsPageHasNoMenu(t *testing.T) {
	f := fake.NewInstant()
	f.SetPermission(perm.Shortcuts, perm.Allowed, false)
	e, _ := testEnv(f)
	e.Mac, e.Linux = false, true
	p := New(e)
	p.tab = tabPermissions
	tt := ui.NewTester(p.View, 1000, 900)
	tt.Frame()
	if !tt.HasText("全局快捷键") || tt.Click("更多") == nil {
		t.Fatalf("授权: %q", tt.Texts())
	}
}

// Windows may ask about its firewall once other devices are let in; the row
// says which network to allow, while the switch is on, on Windows alone.
func TestAllowLANSaysWindowsFirewall(t *testing.T) {
	const hint = "Windows 询问时，允许「专用网络」"
	for _, windows := range []bool{true, false} {
		f := fake.NewInstant()
		s := f.Settings()
		s.AllowLAN = false
		if err := f.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(f)
		e.Mac, e.Windows = !windows, windows
		p := New(e)
		p.tab = tabProxy
		tt := ui.NewTester(p.View, 1000, 1200)
		says := func() bool {
			return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, hint) })
		}
		if says() {
			t.Fatalf("windows=%v off: %q", windows, tt.Texts())
		}
		clickRole(t, tt, ui.RoleSwitch, "允许局域网连接")
		tt.Frame()
		if says() != windows {
			t.Fatalf("windows=%v on: %q", windows, tt.Texts())
		}
	}
}
