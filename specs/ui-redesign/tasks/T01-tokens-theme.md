# T01 令牌、主题与视觉规范
指派：opus　　依赖：无

背景：颜色、字号、圆角、阴影、时长的唯一来源，后面所有卡都用它。做完后还没改的页面也会立即换成新颜色。

要做到：
- 实现 spec §3 的全部取值和 `env.Tokens(c)`、`env.Text`、`env.Num`、阴影、动效时长。字号按 §2 的形态取值；T05 完成前先按现有的 `Phone` 判断桌面或手机。
- `Theme` 字段按 §3.1 填。从 `LightTheme()`/`DarkTheme()` 派生，把系统强调色清零后再 `WithPreferences`。
- `envtest.CheckDesign(t, dir)` 按 spec §11 检查；旧的 `TestDesignScales` 加入新刻度，继续管没改的包，自动跳过目录里已有 `design_test.go` 的包（`internal/view` 自己除外）。
- `DESIGN.md` 重写为新规范：原则（第一条是 spec §7.1 的文字原则）、令牌表、控件用法、动效、检查方法。旧的「不用阴影」「只用主题色」「标题 20」「侧栏 200」等不能残留。仍然有效的要保留：`Kit.Mark` 的用法，手机对话框的键盘规则（DialogFields、DialogError、KeepFocus）。

范围：
- 改：新建 `internal/view/env/tokens.go`、`internal/view/env/routecolor.go`；`internal/view/env/palette.go`、`internal/view/env/widgets.go` 的 `StatusText`；`internal/view/shell.go` 的主题注入（`View` 开头）；`internal/view/tray_panel.go` 取主题的一处；`internal/view/shell_phone.go` 与 `internal/view/env/phone.go` 的 `MaterialPhoneTheme`（删除）；`internal/view/stats/routes.go` 的配色函数（移到 env，原处改为调用）；`internal/view/design_test.go`；新建 `internal/view/env/envtest/design.go`；`DESIGN.md` 全文；`docs/design.md` §2 第 5 条、§3
- 不许碰：各页面的布局代码；Go 依赖
- 可参照：`internal/view/env/phone.go` 现有的 `MaterialPhoneTheme`（怎么派生 Theme）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view -run "TestDesign" -count=1` 通过
- [ ] 新测试 `TestTokenContrast`：spec §3.1 所有小号文字与底色的组合，浅色、深色都 ≥4.5:1
- [ ] 新测试 `TestThemeIgnoresSystemAccent`：`SetPreferences` 给一个红色系统强调色，主按钮仍是 Accent
- [ ] 新测试 `TestHighContrast`：打开增强对比度后 Muted 等于 Text，`env.Tokens(c)` 的描边宽度大于 0
- [ ] `grep -rn MaterialPhoneTheme internal/view` 没有结果
