# T07 agent 请求与菜单栏反馈
指派：opus　　依赖：T02、T04、T05
背景：一分钟从用户看得到时开始算，一处回答处处消失。
范围：
- 要改：`internal/rpc/guard.go`、`windowops.go`、`internal/view/agents.go`、`internal/view/background.go` 的 decide、`main_split.go` 的 backgroundPrompt、`internal/split/`：把请求送到窗口，由窗口回答（只有界面可调用）
- 要改：给菜单栏面板的列表接口（spec §10）
- 要改：spec §8
- 要改：`internal/view/tray.go`、`internal/view/trayart/`：`Flash(文字)`（macOS），Windows、Linux 用可替换的静音通知；有 agent 请求时的图标（spec §10、§2.3 `tray` 一行）
- 不许碰：`internal/view/tray_panel*.go`（菜单栏 spec）
- 参照：`internal/rpc/guard_test.go`
完成标准：
- [ ] `TestAgentDeadline` 通过；没有通知权限时打开窗口，不申请权限
- [ ] 自动弹出后 0.5 秒内按钮不响应，有测试
- [ ] `go test -race ./internal/rpc ./internal/view` 通过
- [ ] 面板开着时不 Flash；订阅、同步不改图标；现有五种图标状态不变，有测试
