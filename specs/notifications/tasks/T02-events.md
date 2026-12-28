# T02 事件表与作废
指派：opus　　依赖：无
背景：现在每个来源各写各的 Notice，界面靠 Kind 猜。后面的投递、消息、提示都读这张表。
范围：
- 要改：`internal/app/api.go` 的 `Notice` 及所有产生它的地方（spec §2 的来源列）
- 要改：失败累计、合并计数、按平台写文案、原因归类与原文分开
- 要改：`internal/rpc/errkinds.go` 的「已告知」标记
- 要改：spec §2、§11 前四行
- 不许碰：`internal/view/` 的样子，只做能编译的适配
- 参照：`internal/app/lifecycle_resilience_test.go`
完成标准：
- [ ] `TestEventTable`、`TestOneFailureOnePlace` 通过
- [ ] 恢复后发出作废，每个有作废条件的键都有测试
- [ ] `go test -race ./internal/app ./internal/rpc` 通过
