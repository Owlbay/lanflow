# T01 浮层的共用外观
指派：sonnet　　依赖：无
背景：提示、菜单、对话框、面板共用一套底色、圆角、按钮位置。弹窗和菜单栏 spec 也依赖它。
范围：
- 要改：`internal/view/env/tokens.go`、`tokens_test.go`、`DESIGN.md`：spec §5 的新值和改值，以及 dialogs §3.1 标「补」的三项
- 要改：`internal/view/env/menu.go`、`sheet.go`、`dialog.go` 只换用到的令牌
- 要改：`internal/view/env/` 或 `internal/view/kit.go` 的 `Banner` 按 spec §5 重画（圆角、内边距、图标、三端按钮位置、展开收起）
- 不许碰：各弹窗的布局和内容（[dialogs](../../dialogs/spec.md)）
- 参照：现有令牌的对比度测试
完成标准：
- [ ] 新令牌的深浅两套和高对比度都过对比度测试
- [ ] 深色里菜单与卡片不同色，有断言
- [ ] `go test ./internal/view/...` 通过
