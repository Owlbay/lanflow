# T04 服务层：取消启动、取消测速、换端口
指派：opus　　依赖：无

背景：界面的「再点一次可取消」「停止 3/9」「换端口」需要服务层支持，现在都没有。

要做到：
- 按 spec §8.2 的签名和语义。`CancelStart` 不得等待 `opMu`。
- 取消后不能留下：半启动的内核进程、已写但没生效的系统代理或 DNS、占着的端口。
- `TestDone/TestTotal` 在多个测速同时进行时合计，全部结束后归零。

范围：
- 改：`internal/app/api.go`、`lifecycle.go`、`portwait.go`、`ctx.go`、`proxies.go`、`switches.go`、`service.go` 与对应测试；`internal/model/model.go`（`Status`、`ProxySnapshot` 新字段，以及 `UIState` 的 `HapticsOff bool` 和 `ProxyGroupSel string`，后两个只加字段，由 T22、T11 使用）；`internal/rpc/levels.go`、`protocol.go`；`internal/app/remote`（重新生成，另改 `cache.go`）；`internal/app/fake/fake.go`；`docs/service-split.md`、`docs/architecture.md` 的接口部分
- 不许碰：`internal/view`；启动流程的先后顺序
- 可参照：`lifecycle.go` 里安卓用户停止 VPN 时「返回 nil、不算错误」的处理

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestCancelStart`：分别卡在等地理数据、等端口、校验、等就绪四处时取消，1 秒内返回，状态 stopped，再启动成功
- [ ] 新测试 `TestCancelStartThenStart`：取消后马上再点连接，最终为运行中
- [ ] 新测试 `TestCancelStartFromSystemProxy`：由打开系统代理触发的启动被取消，系统代理未开、无错误
- [ ] 新测试 `TestCancelDelayTests`、`TestDelayProgress`、`TestSuggestPort`
- [ ] `go test -race ./internal/app/... ./internal/rpc/... -count=1` 通过；`go generate ./internal/app/remote` 后工作区没有多余差异
