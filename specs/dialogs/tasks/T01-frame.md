# T01 弹窗骨架和确认框
指派：opus　　依赖：notifications/T01
背景：标题、按钮、关闭、拖动、键盘、动效统一做一次，后面每个弹窗只管内容。
范围：
- 要改：`internal/view/env/dialog.go`、`sheet.go` 及测试（spec §11 列出的）
- 要改：`internal/view/shell_dialogs.go` 里确认框的画法
- 要改：spec §3.2～§3.4、§4～§6
- 要改：`DESIGN.md` §5.4 同步改
- 不许碰：各弹窗的内容；`tokens.go`
- 参照：`internal/view/env/sheet_test.go` 的拖动和打断用例
完成标准：
- [ ] `TestDialogButtonsAtBottom`（此时只测骨架和确认框）、`TestDiscardOnlyWhenChanged`、`TestDialogBusyAndFail`、`TestDangerFocus` 通过
- [ ] 还没改内容的旧弹窗也能正常显示和操作
- [ ] `go test ./internal/view/...` 通过
