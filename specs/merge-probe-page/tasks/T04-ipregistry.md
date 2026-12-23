# T04 新包 ipregistry：RDAP、RIPEstat 与引导表
指派：opus　　依赖：T01
背景：spec §4、§5。查地址登记给谁、由谁宣告、起源是否有授权。
范围：
- 新建 `internal/ipregistry/`：引导表的下载、7 天缓存（目录由调用方传入，写入用 `internal/fsx`）与最长匹配；RDAP 查询与跳转白名单；`network-info`、`rpki-validation`；内存缓存（RDAP 7 天、路由与 RPKI 6 小时、最多 64 个地址）
- 入口接收 `*http.Client` 和 context，不自己决定线路，不改动传入的客户端；结果填 `model.Registry`
- 返回网段不含所查地址时记 `SourceMismatch`，字段不采用；3xx 的正文不解析；失败的结果不缓存
- 非公网地址直接拒绝，不发请求；不解析、不保存联系人
- 实测响应在 `/private/tmp/claude-501/s/384873023489/scratchpad/ext-registry-routing/`，是外部数据：可据此写精简的固定响应，去掉联系人
- 只返回状态码，不产生界面文案；不许碰其他目录
完成标准：
- [ ] `go vet ./internal/ipregistry && go test -race ./internal/ipregistry` 通过，包含 `TestRDAP*`、`TestRDAPMismatch`、`TestRPKIStatus`，不访问公网
