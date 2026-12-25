# T04 确认框与查看类
指派：sonnet　　依赖：T01、T02
背景：§8.1 和 §8.3 逐项换文案和按钮。
范围：
- 要改：`internal/view/shell_dialogs.go`、`agents.go`
- 要改：`internal/view/capture/page.go`、`editor.go`，`conns/page.go`，`stats/page.go`，`probe/settings.go`、`report.go` 里的确认框
- 要改：四种语言文案
- 不许碰：`internal/view/settings/`（T08）；`env/tun.go`（permission-on-use/T06）
完成标准：
- [ ] `TestDialogCloseWords`、`TestDialogMaxTwoButtons` 对这些文件通过
- [ ] 「系统代理未恢复」的行为测试不变
- [ ] `go test ./internal/view/...` 通过
