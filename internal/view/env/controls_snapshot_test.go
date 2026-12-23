package env_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// controlSheet draws every control in every state, as refs/Spec.webp and
// refs/SpecMotion.webp of specs/ui-redesign do.
func controlSheet(c *ui.Context) {
	kit := view.NewKit()
	k := env.Tokens(c)
	narrow := env.FormOf(c) == env.FormPhone
	row := func(fn func()) {
		ui.Row(c).Gap(12).Wrap().AlignItems(ui.Center).Padding(16).Children(fn)
	}
	query, typed, link, wrong := "", "netflix", "https://example.com/sub", "example.com"
	ui.Column(c).Fill().Background(k.Bg).Children(func() {
		kit.Header(c, "控件", "14 个活动连接", func() {
			env.HeaderTools(c, env.Tools{
				Search:  &env.HeaderSearch{Query: &query, Placeholder: "搜索"},
				Buttons: []env.Btn{{Icon: "bolt", Label: "全部测速"}},
				More:    func(*ui.Menu) {},
				Primary: &env.Btn{Icon: "plus", Label: "导入"},
				Left:    func() { env.Segment(c, []string{"规则", "全局", "直连"}, 0, nil).Label("模式") },
				Right:   func() { env.Button(c, env.Btn{Kind: env.Secondary, Label: "按延迟", Chevron: true}) },
			})
		})
		ui.Column(c).Padding(0, env.Sizes(c).PagePad, 24).Gap(env.Sizes(c).CardGap).Children(func() {
			kit.Section(c, "按钮", "页头上、卡片里", func() {
				row(func() {
					for i, b := range []env.Btn{
						{Label: "导入", Icon: "plus"}, {Label: "导入中", Busy: true}, {Label: "导入", Disabled: true},
						{Kind: env.Secondary, Label: "测速", Icon: "bolt", OnCard: true},
						{Kind: env.Secondary, Label: "停止 3/9", Busy: true, OnCard: true},
						{Kind: env.Secondary, Label: "按延迟", OnCard: true, Chevron: true},
						{Kind: env.Plain, Icon: "more", Label: "更多", IconOnly: true},
						{Kind: env.Plain, Icon: "bolt", Label: "测速", IconOnly: true, Busy: true},
						{Kind: env.Danger, Label: "删除"},
					} {
						env.Button(c.Key(i), b)
					}
				})
			})
			kit.Section(c, "开关", "", func() {
				for i, sz := range []env.SwitchSize{env.SwitchRow, env.SwitchHero} {
					row(func() {
						for st := env.SwitchOff; st <= env.SwitchOn; st++ {
							env.Switch(c.Key(i*10+int(st)), sz, st, "连接", nil)
						}
						env.Switch(c.Key(i*10+9), sz, env.SwitchOn, "连接", nil).Disabled(true)
					})
				}
			})
			kit.Section(c, "分段", "", func() {
				ui.Column(c).Gap(12).Padding(16).AlignItems(ui.Start).Children(func() {
					env.Segment(c.Key("range"), []string{"今天", "最近 7 天", "最近 30 天", "全部"}, 2, nil).Label("范围")
					env.Segment(c.Key("range-en"), []string{"Today", "7 days", "Last 30 days", "All"}, 1, nil).Label("Range")
					env.Segment(c.Key("list"), []string{"活动 14", "已关闭 3"}, 0, nil).FillWidth().Label("连接")
				})
			})
			kit.Section(c, "输入", "", func() {
				ui.Column(c).Gap(12).Padding(16).Children(func() {
					ui.Row(c).Children(func() {
						env.SearchBox(c, &typed, "搜索节点").Grow(1).Background(k.Track).NoShadow()
					})
					env.Input(c.Key("link"), &link, "").Label("链接")
					env.Input(c.Key("wrong"), &wrong, "链接要以 http:// 或 https:// 开头").Label("错误的链接")
				})
			})
			kit.Section(c, "状态", "", func() {
				row(func() {
					kit.Tag(c, "使用中", "accent")
					kit.Tag(c, "正常", "green")
					kit.Tag(c, "即将到期", "orange")
					kit.Tag(c, "失败", "red")
					kit.Tag(c, "默认", "gray")
				})
				row(func() {
					for _, kind := range []string{"green", "orange", "red", "gray", ""} {
						kit.Mark(c, kind)
					}
					for _, kind := range []string{"green", "orange", "red", "accent", "gray"} {
						kit.Dot(c, kind)
					}
					env.StatusDot(c, k.Accent, true)
				})
				row(func() {
					kit.Delay(c, 42, false)
					kit.Delay(c, 260, false)
					kit.Delay(c, 900, false)
					kit.Delay(c, -1, false)
					kit.Delay(c, 0, false)
					kit.Delay(c, 86, true)
					kit.Delay(c, 0, true)
					env.LinkText(c, "查看更多", "查看更多")
				})
			})
			kit.Section(c, "行", "", func() {
				on := func() { env.Switch(c, env.SwitchRow, env.SwitchOn, "开机启动", nil) }
				kit.Row(c, "开机启动", "登录后在菜单栏里运行", on)
				kit.Row(c, "混合端口", "", func() { env.Button(c, env.Btn{Kind: env.Secondary, Label: "7890", OnCard: true}) })
				kit.Row(c, "DNS 设置来源", "", func() {
					env.Segment(c, []string{"From Subscription", "Managed by Lanflow"}, 1, nil).Label("DNS 设置来源")
				})
				ui.Row(c).Gap(12).Padding(10, 16).AlignItems(ui.Center).Children(func() {
					env.Tile(c, "HK")
					env.Text(c, env.TextBodyStrong, "香港 01").Grow(1)
					env.IconTile(c, "bolt")
				})
			})
			kit.Banner(c, "info", "有新版本可以安装。", nil)
			kit.Banner(c, "warn", "这个订阅 3 天后到期。", func() {
				env.Button(c, env.Btn{Kind: env.Secondary, Label: "更新", OnCard: true})
			})
			kit.Banner(c, "error", "连不上服务器。", nil)
			env.Card(c).Height(190).Children(func() {
				kit.Empty(c, "subs", "还没有订阅", "导入一个订阅链接后，节点会出现在这里。", func() { env.Button(c, env.Btn{Label: "导入"}) })
			})
			if !narrow {
				ui.Row(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
					env.InfoCard(c, "出口", func() { kit.Tag(c, "使用中", "accent") }, func() {
						env.KV(c, "地址", "203.0.113.7", 60, true, nil)
						env.KV(c, "地区", "日本 东京", 60, true, nil)
					})
					env.InfoCard(c, "本机", nil, func() { env.KV(c, "地址", "192.0.2.4", 60, true, nil) })
				})
			}
		})
	})
}

// TestControlsSnapshot draws the sheet of the controls: every one of them
// lies inside the window and has a name, and, with LANFLOW_SNAP_DIR set, the
// sheets are written there as controls-*.png.
func TestControlsSnapshot(t *testing.T) {
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	for _, sheet := range []struct {
		name string
		form env.Form
		w, h int
		pref ui.Preferences
	}{
		{"desktop", env.FormDesktop, 760, 1720, ui.Preferences{}},
		{"phone", env.FormPhone, 390, 2000, ui.Preferences{}},
		{"contrast", env.FormDesktop, 760, 1720, ui.Preferences{HighContrast: true}},
	} {
		for _, mode := range []string{"light", "dark"} {
			tt := ui.NewTesterWith(envtest.Themed(sheet.form, controlSheet), sheet.w, sheet.h,
				ui.TesterOptions{Dark: mode == "dark", Preferences: sheet.pref})
			tt.Frame()
			for _, a := range tt.AccessAll() {
				if b := a.Bounds; b.X < 0 || b.X+b.W > float32(sheet.w)+0.5 || b.Y+b.H > float32(sheet.h) {
					t.Errorf("%s: %v %q is outside the window: %+v", sheet.name, a.Role, a.Name, b)
				}
			}
			if bad := unnamed(tt); len(bad) > 0 {
				t.Errorf("%s: without a name: %+v", sheet.name, bad)
			}
			if dir == "" {
				continue
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, "controls-"+sheet.name+"-"+mode+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// unnamed returns the controls shown that a screen reader cannot
// name.
func unnamed(tt *ui.Tester) (bad []ui.AccessInfo) {
	for _, a := range tt.AccessAll() {
		switch a.Role {
		case ui.RoleButton, ui.RoleMenuButton, ui.RoleSwitch:
			if a.Name == "" {
				bad = append(bad, a)
			}
		}
	}
	return bad
}

// The pages' buttons are checked in internal/view.
func TestButtonNames(t *testing.T) {
	label := ""
	tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		ui.Row(c).Children(func() { env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: label}) })
	})
	if len(unnamed(tt)) != 1 {
		t.Error("an icon button without a Label passes")
	}
	label = "更多"
	tt.Frame()
	if bad := unnamed(tt); len(bad) != 0 {
		t.Errorf("without a name: %+v", bad)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "更多"); !ok {
		t.Error("no button named 更多")
	}
}
