# T05 新包 iplist：名单下载、校验、存储与查询
指派：opus　　依赖：T01
背景：spec §8。更新失败不能丢掉可用的旧名单，过期名单不能给出否定结论。
范围：
- 新建 `internal/iplist/`：七份名单的来源表与解析器、条件请求、替换前检查、原子替换与上一版回退、过期判断、查询结构、空闲释放、清空
- 目录、时钟和按顺序尝试的 `*http.Client` 由调用方传入；查询返回 `[]model.ListHit` 与实际比对过的名单 ID；另提供按 ASN 查 ASN-DROP
- 查询要返回所有包含该地址的前缀的标签，不能只返回最长的一条
- 大文件流式解析，解析峰值要小：手机与桌面的 Go 内存软上限是 64 MB，后台服务是 32 MB
- 同一名单同时只有一次更新；更新、查询、释放、清空可并发
- 实测文件在 `/private/tmp/claude-501/s/384873023489/scratchpad/ext-lists/`，是外部数据：只用于本地核对，不提交完整文件，固定响应自己写小样本
- 只返回状态码；不许碰其他目录
- 可参照：`internal/fsx/fsx.go`、`internal/app/cores_releases.go`（ETag）、`internal/locate/lookup.go`（懒加载与释放）
完成标准：
- [ ] `go vet ./internal/iplist && go test -race ./internal/iplist` 通过，包含 `TestListUpdate*`、`TestListLookup`，不访问公网
- [ ] 报告写明：用实测文件时每份名单的条数、常驻内存和解析峰值，是否满足 spec §8 的上限
