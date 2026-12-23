# T24 托盘面板与外壳里的小对话框
指派：sonnet　　依赖：T09、T23

背景：布局不变，换成新颜色和控件。

不能丢的功能：速度；agent 授权；三个开关块；解密行；模式；节点浏览、搜索、固定；订阅菜单；页脚；更新说明弹窗的各阶段。

范围：
- 改：`internal/view/tray_panel*.go`、`internal/view/feedback.go`、`internal/view/shell_update_dialog.go`、`internal/view/agents.go`、`internal/view/background.go`（只有界面部分）及测试；`internal/i18n/en_view_tray.go`、`en_feedback.go`、`en_update_shell.go`
- 不许碰：`internal/view/tray.go`、`internal/view/trayart`、原生菜单
- 参照：T06 的 `env/connstate.go`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view -run "Tray|Feedback|Update|Agent" -count=1` 通过
- [ ] 面板仍为宽 352、高不超过 580
