# T11 接入登记与路由、双栈、耗时与路径说明
指派：opus　　依赖：T04、T10
背景：spec §4–§7。把深度核对放进同一轮，仍走同一条路径。
范围：
- 要改：`internal/app/` 中检测一轮的文件、`leak.go`（IPv6 明细的 NAT64 / DNS64）、测试和英文条目
- 登记与路由最多两个地址；PTR 经本轮同一路径查 Cloudflare 的 DNS over HTTPS（见 spec §5）；双栈用两个字面地址；`SameExit`、`PathNote`、与直连地址的对比、完整度
- 系统 DNS 由 Lanflow 接管时，NAT64 写「未判断」
- 顺带补上结束本轮的两处：热重载写入新的 `st.Mode` 之后；用户断开全部连接时
- 不许碰：`internal/view/**`、`internal/ipregistry` 的对外行为（确有缺陷时在报告里说明并修）
完成标准：
- [ ] `go test ./internal/app/... ./internal/i18n` 与 `go test -race -run 'Probe|Leak' ./internal/app` 通过
- [ ] 有测试断言：经节点时所有登记请求都走节点客户端；停止后不再有新请求；关闭 `Registry`、`DualStack` 后不访问对应主机；三个以上地址时只查两个
