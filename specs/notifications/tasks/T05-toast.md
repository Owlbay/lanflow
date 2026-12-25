# T05 提示条
指派：opus　　依赖：T01、T02
背景：黑条换成胶囊和卡片，三个固定位置，撤销不再被挤掉。
范围：
- 要改：`internal/view/shell_toast.go`、`internal/view/env/notify.go`、`env/undo.go`
- 要改：三端位置、手机横屏与键盘弹出的一行卡片、大字号、滑动关闭、触感
- 要改：spec §3、§4，四种语言；离屏快照
- 不许碰：调用处的文案（T09）
- 参照：`internal/view/undo_test.go`、`notify_test.go`
完成标准：
- [ ] `TestUndoNeverEvicted` 通过
- [ ] 平板与内容左边对齐；手机点击范围不小于 44，有断言
- [ ] 快照与 refs 对照；`go test ./internal/view/...` 通过
