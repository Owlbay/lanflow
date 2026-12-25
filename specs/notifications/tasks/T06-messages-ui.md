# T06 铃铛与消息页
指派：opus　　依赖：T01、T03
背景：错过的提示有地方找。
范围：
- 要改：`internal/view/shell_sidebar.go`、`phone_more.go`、`shell_phone.go`，新建消息面板与页面
- 要改：spec §6，手机左滑忽略，⌘K 能搜到「消息」；离屏快照
- 不许碰：`internal/split/`
完成标准：
- [ ] 数字只数待处理；打开即已读；恢复后自动移走，有测试
- [ ] 开窗最多弹一张卡片，有测试
- [ ] `go test ./internal/view/...` 通过
