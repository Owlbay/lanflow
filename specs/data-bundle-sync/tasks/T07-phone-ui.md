# T07 手机端设置页（iOS / Android）
指派：sonnet　　依赖：T04
背景：手机端的同一组入口和确认界面；Android 隐藏 iCloud 入口（决策 14）。
范围：
- 新建 `internal/view/settings/databundle_phone.go` 及测试；在 `phone_general.go` 中只加入口
- 冲突列表在窄屏上用单列卡片展示，批量操作放在顶部
- 文字放在新文件 `internal/i18n/en_databundle_phone.go`
- 可参照：`override_phone.go`、`phone_forms.go`
- 不许碰：T06 的 `databundle.go`（可以调用其中导出的纯函数，但不修改它）
完成标准：
- [ ] `go test ./internal/view/settings -run DataBundlePhone` 通过
- [ ] `go test ./internal/i18n` 通过
- [ ] 运行 `scripts/build-ios.sh` 和 `scripts/build-core-android.sh` 编译通过；如需在模拟器上验证，先问用户
