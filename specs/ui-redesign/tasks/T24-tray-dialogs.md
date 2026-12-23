# T24 托盘面板与外壳里的小对话框
指派：sonnet　　依赖：T09、T23

背景：布局不变，换成新颜色和控件。

要做到：
- `internal/view/background.go` 的退出确认改成「内核也会停止。」，和窗口里的一致，并删掉 `internal/i18n/en_view_shell.go` 里的旧条目（这个文件加进范围）；`tray_panel_controls.go` 的「系统代理已关闭」提示删掉。托盘面板是另一个窗口，要自己接上自绘菜单。
- 连接状态统一用 `env.ConnStateOf(st, mobile)`（`.Label()` 是文字，`.Kind()` 给 `env.ToneOf`）、`env.ConnReason(st)`、`env.CanCancelStart(st, api.CoreDownload())`（T06），不另写判断。

不能丢的功能：速度；agent 授权；三个开关块；解密行；模式；节点浏览、搜索、固定；订阅菜单；页脚；更新说明弹窗的各阶段。

范围：
- 改：`internal/view/tray_panel*.go`、`internal/view/feedback.go`、`internal/view/shell_update_dialog.go`、`internal/view/agents.go`、`internal/view/background.go`（只有界面部分）及测试；`internal/i18n/en_view_tray.go`、`en_feedback.go`、`en_update_shell.go`
- 不许碰：`internal/view/tray.go`、`internal/view/trayart`、原生菜单
- 参照：T06 的 `env/connstate.go`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view -run "Tray|Feedback|Update|Agent" -count=1` 通过
- [ ] 面板仍为宽 352、高不超过 580
