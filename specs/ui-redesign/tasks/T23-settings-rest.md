# T23 设置：覆写、内核、同步、备份、更新
指派：sonnet　　依赖：T22

背景：按 T22 的写法换完其余分栏。

要做到：
- 安卓平板的设置里要有「分应用代理」，现在只有手机形态有。
- 对话框同样遵守 T22 写的 `sectionDialogs`、`field.take` 规则。

- 手机的缓存行已改用 `p.cacheRow`，`caches.go` 的 `phoneCacheRows` 没人调用了，删掉。
- 旧按钮、旧下拉和 `env.Columns` 全部换完后，测试里的 `chooseOption` 去掉兼容旧下拉的那一半。

不能丢的功能：各分栏全部现有项与状态；YAML / 脚本编辑器和差异预览；同步冲突与口令；导入合并选择；内核版本列表与通道；应用内更新进度；安卓分应用代理、通知速度、电池、唤醒锁。

范围：
- 改：新建 `internal/view/settings/design_test.go`（检查整个包）；`internal/view/settings/` 下 `override.go`、`override_editor.go`、`override_phone.go`、`runtime_config.go`、`kernel.go`、`kernel_geo.go`、`mirror.go`、`cores.go`、`caches.go`、`configsync.go`、`syncpass.go`、`backup.go`、`databundle.go`、`databundle_phone.go`、`update.go`、`android_update.go`、`phone_android_ui.go`、`feedback.go` 及对应测试（含 `keyboard_test.go`）；`internal/i18n` 里这些功能的 `en_*.go`
- 不许碰：T22 的文件；同步、数据包、更新的流程；文字可以按 [copy.md](../copy.md) 缩短，但含义、后果和安全说明不变（见 `specs/data-bundle-sync`、`specs/sync-integrity`、`specs/update-notes-dialog` 的已拍板决策）
- 参照：T22 改完的 `dns.go`、`general.go`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/settings -count=1` 通过
- [ ] 删除覆写走撤销；删除备份、删除内核版本仍弹确认框
