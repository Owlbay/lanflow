# T10 ProbeAll：编排、停止、同路径
指派：opus　　依赖：T02、T03、T08、T09
背景：spec §3、§4、§5、§7。一轮检测的编排、探测组占用、停止与路径一致性都在这里。本卡只做回显、风险、解锁和泄漏；登记、双栈、名单、历史由 T11–T13 接上。
范围：
- 要改：`internal/app/probe.go`（按「一轮的编排 / 来源请求 / 发布」分文件）、`internal/app/leak.go`（拆出可取消的内部函数，对外签名不变）、`api.go`、`service.go`、`lifecycle.go`、`switches.go`、`watch.go`（只加「结束本轮」，位置见下）、`internal/app/fake/probe.go`、`internal/rpc/levels.go`、`protocol.go`（版本升到 4）、`internal/app/remote/cache.go`、`go generate ./internal/app/remote` 的产物、测试和英文条目
- 结束本轮的位置：停止、重启、异常退出、外部停止、换内核、所有热重载之前、切换模式；网络变化与唤醒放在 `watch.go` 已判定网卡变化或唤醒之后，不放在 Lanflow 自己改 DNS / TUN 也会触发的那个事件里。只取消、作废编号，不等待
- 锁序 `opMu` → `mu`；`mu` 不跨网络请求；`emit` 会同步回读接口，必须先解 `mu`；`probeExitMu` 不可重入，用可取消的取锁
- 设置里关闭的来源不请求，记 `SourceOff`；暂停的来源记 `SourcePaused`
- 删除 `fetchIPAPI`。`IPReport` 旧字段与 `RiskInfo` 保留并由主地址填写，让现有页面继续可用（T15 删除）；缺失的评分不得设 `HasScore`
- 假后端给出 spec 验收的五种状态，并填好登记、双栈、耗时、名单命中的样例数据，供 T14 画界面
- 不许碰：`internal/view/**`、`unlock.go` 的判定表、`exits.go` 的后台探测行为
- 可参照：`probeUnlock` 逐项发布；`fetchYouLoop` 的 `youGen`；`probe_test.go` 的 `siteServer`；`exits.go` 的 `probeNodeLocked`
完成标准：
- [ ] `go test ./internal/app/... ./internal/locate ./internal/rpc/... ./internal/mcp ./internal/ctl ./internal/view/probe ./internal/i18n` 通过，包含 `TestProbeAllFallback`、`TestProbeAllBudget`、`TestProbeAllDirectBound`、`TestProbeAllStop`、`TestProbeSourceOff`、`TestSourcePause`、`TestProbeLastKnown`
- [ ] `go test -race -run 'Probe|Leak' ./internal/app` 通过
- [ ] 有测试断言：agent 级别不能调用新接口；`ProbeIP(target, false)` 只访问 Cloudflare；后台出口探测不访问 ipify
- [ ] `git grep -n 'ip-api\.com' -- internal/app` 没有输出；重新生成后没有新的差异
