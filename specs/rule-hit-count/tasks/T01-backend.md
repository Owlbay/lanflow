# T01 后端：位置对应、刷新与事件
指派：opus　　依赖：无
背景：给其他卡提供 `CustomID`、`RefreshRules()`、`TopicRuleHits`。先做这张。
范围：`internal/profile/compose.go`（必要时 capture/advanced/coexist/tailscale 的去重处）、`internal/profile/profile.go` 的 Output；`internal/model/model.go`；`internal/app` 的 rules.go、lifecycle.go、takeover.go、service.go、api.go、configsync.go（仅事件判断）；`internal/app/remote`、`internal/rpc`（重新生成 manifest 与 client）、`internal/app/fake`；对应测试；相关文档。
- 假后端的运行时规则改用内核写法（`DomainSuffix`、`GeoSite`、`Match`，域名小写），带 `CustomID`，这样界面测试才能测出真实问题；因此需要改的界面测试数据可以改，但不改 `internal/view` 的非测试代码（T02 做）。
- `matchFrom`、测试后刷新、一次性客户端读取前同步刷新也在本卡。
- 注意 `commit()` 早于内核接受配置；所有保存和恢复 `runtimeHash`、`dialers` 等状态的地方都要核对。
- 不碰：`internal/view/**` 非测试代码、`internal/view/probe`、`validateCustomRule` 的规范化（T03）、解密规则被清掉的问题。
完成标准：
- [ ] spec 验收标准中属于后端的各条都有测试，且在改动前会失败
- [ ] `go vet ./...`、`go test ./...` 通过（慢的包拆开并行）
- [ ] `go generate` 的产物与源码一致
