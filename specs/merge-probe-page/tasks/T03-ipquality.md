# T03 新包 ipquality：来源解析与按地址归并
指派：opus　　依赖：T01
背景：spec §5、§6。所有「显示未知还是显示结论」的判断都在这里。
范围：
- 新建 `internal/ipquality/`：Cloudflare Trace、ipify、IPQuery、IPPure 的响应解析；HTTP 结果到来源状态的转换；归并；完整度；PTR 与名称的弱线索；来源暂停（计数、到期、`Retry-After`，时钟由调用方注入，可并发使用）
- 包内不创建 `http.Client`，不读本地库，不依赖 `internal/app`、`internal/locate`；归并时由调用方传入「地址 → 本地 `EndpointInfo`」和名单命中
- 只返回状态码与数据，不产生界面文案（i18n 检查不扫描这个包）
- `locate.Kind` 返回 `IPKindResidential` 或 `IPKindISP` 都按「运营商网络」处理，不依赖 T08 的先后
- 不许碰：其他目录
- 可参照：`internal/app/probe.go` 的 `fetchIPAPI`、`fetchIppure`；`internal/locate/probe.go` 的 `parseTrace`
完成标准：
- [ ] `go vet ./internal/ipquality && go test -race ./internal/ipquality` 通过，包含 `TestParseSources`、`TestMergeKind`、`TestMergeRegionBackfill`、`TestMergeAddresses`、暂停规则的测试
- [ ] 固定响应里的地址是公共地址或文档网段，不含真实用户出口
