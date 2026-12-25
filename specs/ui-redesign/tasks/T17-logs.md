# T17 日志页
指派：sonnet　　依赖：T06、T07

背景：换样式，级别改为带数量的分段。

要做到：
- 手机列表加 `.TrackScroll(e.PhoneScroll(<页面>))`，最后一行之后留 `env.BarRoom(c)`，内容才不会被底栏挡住。

不能丢的功能：内核 / Lanflow；四个级别（调试收进 ⋯ 的「显示调试日志」）；暂停与未读数；搜索高亮；自动跟随与「回到底部」；选择复制、复制全部；导出筛选结果；诊断包；在文件夹中显示；换行开关；四种空状态。

范围：
- 改：`internal/view/logs/*.go`；新建 `internal/view/logs/design_test.go`；`internal/view/snapshot_logs_test.go`、`internal/view/phone_logs_test.go`；`internal/i18n/en_view_logs.go`
- 不许碰：`internal/app`
- 参考图：`Logs`、`PadLogs`、`PhoneLogs`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/logs -count=1` 通过
- [ ] 新测试 `TestUndoClearLogs`：清空后新日志照常出现，撤销后旧日志回来且顺序正确；不撤销则 6 秒后真正清空
