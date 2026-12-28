# T05 提示条
指派：opus　　依赖：T01、T02
背景：黑条换成胶囊和卡片，三个固定位置，撤销不再被挤掉。
范围：
- 要改：`internal/view/shell_toast.go`、`internal/view/env/notify.go`、`env/undo.go`
- 要改：三端位置、手机横屏与键盘弹出的一行卡片、大字号、滑动关闭、触感
- 要改：spec §3、§4，四种语言；离屏快照
- 要改：`internal/view/env/tokens.go`、`DESIGN.md`：提示条改用 `Float`，去掉 `Toast`、`OnToast`，MyGo 主题的 `Inverse`（悬停说明）另定取值
- 要改：`internal/view/env/banner.go`：横幅支持「标题 + 说明」（spec §2 各横幅行），只有一句时不变
- 要改：`internal/app/api.go`、`retrynotice.go`：接口 `RetryNotice`，供没有别的操作可重试的事件（系统 DNS、共存层、数据包同步）点「重试」
- 不许碰：调用处的文案（T09）
- 参照：`internal/view/undo_test.go`、`notify_test.go`
完成标准：
- [ ] `TestUndoNeverEvicted` 通过
- [ ] 平板与内容左边对齐；手机点击范围不小于 44，有断言
- [ ] 快照与 refs 对照；`go test ./internal/view/...` 通过
- [ ] 横幅有标题和说明时，三端和大字号都有测试
