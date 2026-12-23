# T02 基础控件与页面骨架
指派：opus　　依赖：T01

背景：四种按钮、三种开关、滑动分段、搜索框、卡片、行、页头。页面卡只摆这些控件。

要做到：
- 实现 spec §4。`Kit` 接口的现有方法名和参数保留，内部换成新样子，让没改的页面继续能编译、能用。
- `Kit.Header` 按 §9 的顺序排列并自动收进 ⋯；`Kit.Section`、`Kit.Row`、`Kit.Empty`、`Kit.Banner`、`Kit.Tag`、`Kit.Delay`、`Kit.Mark` 换新样式。`Kit.Mark` 的五种形状和含义不变，颜色改用 Ok / Warn / Bad / Muted，并放进 `controls` 快照。
- 触感包一层 `env.Haptic`，测试里能记录被调用的种类；桌面空操作；开关由 `env.SetHaptics(on bool)` 设置，默认开，T22 接上设置项。
- 转圈、呼吸只重绘，不重建视图。
- 标签底色换成 `*Soft`：现在绿、灰标签放在浅色页面底上只有约 4.2:1。
- `env/controls_header.go` 的页头只在桌面可以拖动窗口（`DragWindow`），`Mobile` 时不要。

范围：
- 改：新建 `internal/view/env/controls*.go`、`internal/view/env/switch.go`、`internal/view/env/haptic.go`；`internal/view/kit.go`、`internal/view/env/widgets.go`、`internal/view/env/actions.go`、`internal/view/env/clickable.go`、`internal/view/env/searchfit.go`、`internal/view/env/pane.go`、`internal/view/icons.go`；`internal/view/header_test.go`；`internal/i18n/en_view_env.go`
- 不许碰：各页面；`internal/view/env/layout.go`（T05）；`internal/view/env/phone.go`（T07）；`internal/view/env/dialog.go`、`internal/view/env/notify.go`（T03）
- 可参照：`internal/view/overview/phone.go` 的连接按钮（`ButtonBase` 加 `RoleSwitch`）；`internal/view/env/phone.go` 的 `MaterialSwitchRow`（自绘开关）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestSwitchStates`：四种状态的圆钮位置、角色、读出的值；切换中点击会调用 `onTap`
- [ ] 新测试 `TestSegmentSlides`：切换后滑块经过中间位置，途中再切一次能改向
- [ ] 新测试 `TestReduceMotion`（控件部分）、`TestButtonNames`（图标按钮缺 Label 时测试失败）
- [ ] 新增一张控件总表快照 `controls`，浅色深色与 `refs/Spec.webp`、`refs/SpecMotion.webp` 对得上
- [ ] `go test ./internal/view -run TestHeader` 通过：最小窗口下搜索框不窄于 160，或已收成图标
