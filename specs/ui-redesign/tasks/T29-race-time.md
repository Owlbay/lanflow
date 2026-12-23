# T29 缩短界面测试加 -race 的用时
指派：opus　　依赖：T21、T24、T27、T28

背景：CI 用 `go test -race -timeout 20m`，超时就整体失败。

要做到：
- `internal/view` 加 `-race` 跑一遍要约 17 分钟（当时电脑还在跑别的任务），CI 的上限是 20 分钟：测出最慢的测试，减少重复的尺寸和字号组合或拆包，降到 12 分钟以内，不减少检查的内容。
- `internal/view/overview` 加 `-race` 要约 150 秒、`rules` 约 110 秒，也看一眼有没有明显的重复。`TestPhoneHomeFits` 建了 24 个外壳，是候选之一。

范围：
- 改：`internal/view` 下的 `*_test.go`；拆包时新建的测试目录
- 不许碰：产品代码；断言本身（只能合并重复的组合，不能放宽）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test -race ./internal/view -count=1` 的用时写进报告（注明当时电脑负载），不超过 12 分钟
- [ ] 减少的组合逐条列出，说明为什么没有少查内容
