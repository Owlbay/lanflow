# T21 本机泄漏的结论要有证据
指派：opus　　依赖：无
背景：核实发现泄漏检查会把别家代理接管的流量说成「经过 Lanflow」，把超时说成「没有 IPv6」，换网后还显示旧结论。
依据：`spec.md` §7「本机泄漏的结论」第 1–9 条、决策 24。
范围：
- 可改：`internal/app/leak*.go`、`internal/app/exits.go` 中本机公网地址（`state.you`）的取得与清除、`internal/app/watch.go` 与 `internal/app/lifecycle.go` 中只与作废泄漏结果有关的几行、`internal/netx/stun.go`、`internal/platform/netinfo`、手机相关的 `internal/app/deps_phone.go`、`internal/model/probe.go` 中泄漏结果的字段（过期说明等）、对应测试、`internal/i18n/en_app.go`、`docs/limitations.md`。
- 不许碰：`internal/app/unlock*.go`、`reach.go`、`probe*.go`、`internal/iplist`、`internal/view`、`internal/app/fake`、`specs/`。需要 `probe.go` 配合的（如 `endProbeRuns` 作废单独的泄漏检查），在 `leak.go` 提供函数，由 T22 在 `probe.go` 调用；函数名约定为 `(*Service).staleLeak(reason string)`。
要点：
- 不新增需要特权的操作，不改系统 DNS、路由或代理。检测仍只在用户点按钮后发请求。
- 不可靠的判断宁可写未确认，不加没有验证过的探测办法。
完成标准：
- [ ] `go test ./internal/app ./internal/netx ./internal/platform/... ./internal/model ./internal/rpc/... ./internal/i18n` 通过，`go test -race -run Leak ./internal/app` 通过
- [ ] `GOOS=windows`、`GOOS=linux` 的 `go vet` 通过；安卓与 iOS 相关文件按仓库现有办法检查
- [ ] `TestLeakJudgements*` 覆盖第 2–9 条的每个分支，包括：别家 TUN 走同一节点、测试域名按规则直连、别人的 Fake-IP、真实 IP 模式、IPv6 超时 / 503 / 路由读不到 / 临时地址、STUN 与出口不同族、旧出口、换网途中
