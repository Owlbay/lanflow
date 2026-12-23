# T12 接入名单：更新、比对与缓存管理
指派：opus　　依赖：T05、T11
背景：spec §8。
范围：
- 要改：`internal/app/`（新文件放名单的更新与比对；检测一轮里调用比对；`caches.go` 登记；空闲释放接到 `watch.go` 与 `streams.go` 两处）、`api.go`、`internal/app/fake/probe.go`、`internal/rpc/levels.go`、`internal/app/remote/cache.go` 与生成产物、`THIRD-PARTY-NOTICES.md`、测试和英文条目
- 启用（设置从关变开）立即下载，内核未运行时也能更新；关闭后停止使用并删除该组文件；「清理缓存」后内存同步清空
- 刷新在后台进行，不占探测组，不阻塞检测；完成后重新比对已有结果并发 `TopicProbe`
- 命中云厂商或 CDN 网段要参与网络类型归并
- 不许碰：`internal/view/**`
完成标准：
- [ ] `go test ./internal/app/... ./internal/rpc/... ./internal/mcp ./internal/i18n` 与 `go test -race -run 'Probe|List' ./internal/app` 通过
- [ ] 有测试断言：默认设置下一轮检测不访问任何名单主机；Spamhaus 与 Apple 不随第一组启用；下载失败时旧名单仍参与比对
