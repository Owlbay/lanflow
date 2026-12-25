# T05 订阅与聚合订阅的弹窗
指派：opus　　依赖：T02、T03、T04
背景：订阅导入是用得最多的表单。
范围：
- 要改：`internal/view/subs/`：spec §8.2、§8.3、§8.4 中 `subs/` 的各项
- 要改：「粘贴」按钮；打开导入框和深链导入都不再自动读剪贴板（permission-on-use §2.1 剪贴板一行）
- 要改：直接写 `Background(k.Track)` 的底色换成浮层令牌（深色弹窗里与底同色）：`subs/aggregate_dialogs.go`
- 不许碰：聚合的计算逻辑
完成标准：
- [ ] 不点「粘贴」时读剪贴板的函数一次都不被调用，有测试
- [ ] 字段没有减少，有逐项对照
- [ ] `go test ./internal/view/subs ./internal/view` 通过
- [ ] `TestDialogCloseWords`、`TestDialogMaxTwoButtons` 对这些文件通过
