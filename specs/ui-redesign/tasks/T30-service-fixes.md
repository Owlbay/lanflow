# T30 服务层：清空抓包、停止测速、TUN 切换状态
指派：opus　　依赖：T04、T16、T24、T28

背景：三处界面问题的根源在服务层（spec 决策 24、32、40），接口见 [spec.md](../spec.md) §8.2「T30 再改三处」。

要做到：
- `ClearCaptureFlows(through)`：撤销等待期间新来的记录保留。注意窗口和服务分进程时的镜像（`clearEpoch`、`capture.go` 约 482 行）、抓包进程的 `/clear`、清掉之后仍有更新的长连接。`capture/page.go` 的 `clearRecords` 传入点击时的最大 ID，注释同步改。
- `ErrDelayTestsCancelled`：概览和代理页同时测速时，从哪一页停止，概览都不弹数量。`overview/page.go` 的 `testsStopped` 因此没用了就删。
- `Status.TUNChanging` 和 `ErrTUNChanging`：设置页、概览、托盘面板、托盘菜单、全局快捷键、独立后台进程看到同一个状态。`env.TUNTurning` 由它加上窗口自己的安装任务得出；托盘面板的 `pendingTUN` 能删就删。改到一半进程被杀，重启后状态为空。启动内核、改设置等间接切换 TUN 的路径不要求报告状态，但不能死锁。
- `internal/app/capture_check.go` 约 95、105、160 行仍写「选择…」，按钮已叫「选择范围…」，连同 `en_capture_check.go` 的三条一起改。

范围：
- 改：`internal/app/`（`api.go`、`capture.go`、`capture_check.go`、`proxies.go`、`switches.go`、`errors.go`、`fake/`、`remote/` 重新生成）；抓包进程处理 `/clear` 的代码；`internal/rpc/`；`internal/model/model.go`；`internal/view/capture/page.go` 的 `clearRecords`、`cut`；`internal/view/overview/page.go` 的 `testAllDelays`、`cancelTests`；`internal/view/env/tun.go`；`internal/view/tray_panel.go`、`tray_panel_controls.go`、`background.go`、`host.go`；`internal/i18n/en_capture_check.go` 和新错误的英文；以上的测试；`docs/service-split.md` 里相关的说明
- 不许碰：`overview/exitmap*.go`、`globe*.go`（T31）、`capture/list.go`（T33）
- 不改 `copy.md`，改掉的文字在报告里列原文和新写法，由主会话更新
- `internal/view` 目录下的新测试放新文件；不读图片的外壳测试用 T29 的 `newSketch`、`newPhoneSketch`、`newTabletSketch`

完成标准（另见 spec §12）：
- [ ] 新测试 `TestClearCaptureThrough`：清空后来的记录还在；被清的长连接再更新也不出现；远程镜像结果相同
- [ ] 新测试 `TestAllDelaysCancelled`：返回的错误经 RPC 后 `== app.ErrDelayTestsCancelled`；概览没有提示
- [ ] 新测试 `TestTUNChanging`：切换中再调立即返回 `ErrTUNChanging`，实际只切换一次；成功和失败后状态都清空；面板和设置页同时显示「正在开启…」
- [ ] `go test -race ./internal/app/... ./internal/rpc/...` 通过；重新生成后 `git diff` 没有多余变化
