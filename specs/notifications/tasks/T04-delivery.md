# T04 投递：应用内还是系统通知
指派：opus　　依赖：T02、T03、T05、permission-on-use/T08
背景：窗口开着会弹两次；没授权时发送会带出授权框。
范围：
- 要改：`internal/view/background.go`、`shell.go` 的 `systemNotify`、`notify_android.go`、`notify_other.go`
- 要改：窗口焦点上报给服务；固定 ID、替换、撤回；点击去向由键推出（安卓只定接口，由 T12 实现）；`main_split.go` 两个进程都登记点击
- 要改：spec §1、§7 第一阶段
- 要改：`internal/view/feedback.go` 异常退出对话框改成卡片；`internal/view/host.go` 断开时用胶囊、超过 10 秒变卡片，「需要重启后台服务」改成卡片；`internal/view/shell_update.go` 新版本提示；`internal/view/proxies/page.go`、`phone.go` 的链路横幅
- 不许碰：各平台新写的通知代码（T10～T12）
完成标准：
- [ ] `TestForegroundOrSystem`、`TestResolveWithdraws`、`TestNotifyWithoutPermission` 通过
- [ ] 重启后点旧通知仍能到对应位置，有测试
- [ ] `go test ./internal/view ./internal/split` 通过
- [ ] 启动时不再自己弹对话框（上次系统代理没关除外），有测试
- [ ] macOS 虚拟机里，窗口开着但不在最前、窗口关着、Lanflow 已退出，三种情况点通知都到对应页面
