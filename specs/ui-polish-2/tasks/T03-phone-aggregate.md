# T03 聚合订阅编辑器手机布局
指派：opus　　依赖：无
背景：spec §设计 3。改动最大的一张，只换手机画法，编辑状态和保存逻辑共用。
范围：
- 要改：`internal/view/subs/aggregate*.go`（手机分支放新文件 `aggregate_phone.go`）、`internal/i18n/en_aggregate_editor.go`、`internal/view/phone_test.go`（聚合部分）、`docs/aggregate.md`
- 不许碰：`internal/view/subs/dialogs.go`、`internal/profile/**`、`internal/app/**`、桌面分支的布局
- 可参照：`internal/view/subs/phone.go` 的卡片菜单；`settings` 的推入页与 `env.PhoneStack`
完成标准：
- [ ] `TestPhoneAggregateMenu` 通过；快捷与高级模式都没有小于 44 的可点元素
- [ ] 桌面聚合编辑器快照与改动前逐像素一致
- [ ] `go test ./internal/view/subs ./internal/view ./internal/i18n` 通过
