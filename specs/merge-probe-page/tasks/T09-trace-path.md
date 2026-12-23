# T09 可指定路径的出口回显与分段耗时
指派：opus　　依赖：T01
背景：spec §4、§6、§7。现在的回显自己选节点、建客户端、写缓存、回填位置，全绑在一起，没法放进一轮检测里共用同一路径。
范围：
- `internal/locate/`：拆成两步。`Trace(ctx, client, url)` 只返回原始 ip / loc / colo，不回填；`Record` 把节点的结果写入出口缓存并保留往返时间。现有 `Probe` 改为调用这两步，行为不变
- `internal/netx/`：用 `httptrace` 测一次请求的 TCP、TLS、建立、首字节、总耗时。经本机代理的 TCP 是到本机端口的，不得当作目标建连时间；直连客户端的 DNS 查询也会触发 `ConnectStart`，要排除
- `internal/app/deps.go` 与 `fakes_test.go`：`locator` 接口同步；新增「直连检测客户端」依赖，按 spec §7 分平台处理（桌面绑定物理网卡，安卓用普通客户端，iOS 看隧道是否运行），取不到时报错，不回退
- 不许碰：`internal/app/probe.go` 的流程（T10）、`internal/locate/kind.go`（T08）、`internal/app/exits.go` 的行为、`internal/view/**`
完成标准：
- [ ] `go test ./internal/locate ./internal/netx ./internal/app` 通过；`GOOS=android GOARCH=arm64`、`GOOS=windows`、`GOOS=linux` 的 `go vet ./internal/netx ./internal/locate ./internal/app` 通过
