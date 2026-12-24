# T05 设备形态：手机、平板、桌面
指派：opus　　依赖：T01

背景：把 `Phone` 拆成「窄布局 / 移动平台 / 触控尺寸」，平板才能用桌面页面。

要做到：
- 按 spec §2。形态每帧按窗口大小判断，切换时保留状态。
- 平板先用现有侧栏能跑通即可，图标栏由 T06 做。
- `shell.go` 的 `View` 里桌面独有的部分（拖放导入、标题栏拖动、快捷键）平板按能力保留：外接键盘快捷键和拖放保留，标题栏拖动去掉。

范围：
- 改：`internal/view/env/env.go`、`internal/view/env/layout.go`、`internal/view/shell.go`、`internal/view/shell_phone.go`（只改进入条件）、`main_phone.go`、`internal/view/env/tokens.go` 的取值选择；所有引用 `.Phone` 而实际意思是「移动平台」的地方（全仓约 250 处，逐处判断）；检测页不经 `.Phone` 判断的两处：`internal/view/probe/leak.go` 的 `leakFix` 在 `Mobile` 时不生成「TUN 设置」入口（删掉 `probe/phone.go` 里 `f.arg != "tun"` 的特判），`probe/draw.go` 的国旗判断改用 `Mobile`；新建 `internal/view/tablet_test.go`
- 不许碰：页面布局；`Phone` 表示布局的地方保持不变
- 可参照：`docs/phone-ui.md`「手机上隐藏的项」，那张表里的都应看 `Mobile`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestTabletForms`（spec 验收标准里的四种尺寸）
- [ ] 新测试 `TestTabletHidesDesktopOnly`：1180×820 的移动端，各页和设置里不出现系统代理、TUN 开关、开机启动、全局快捷键、内核版本管理；检测页有泄漏结果时没有「TUN 设置」
- [ ] `go test ./internal/view/... -run "TestPhone|TestAndroid|TestIOS"` 通过，手机行为不变
- [ ] 报告里列出改成 `Mobile` 的每一处
