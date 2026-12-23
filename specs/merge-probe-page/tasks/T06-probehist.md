# T06 新包 probehist：本机检测历史
指派：opus　　依赖：T01
背景：spec §11。只存摘要，不存地址原文。
范围：
- 新建 `internal/probehist/`：记录、保留期与条数上限、汇总成 `model.ProbeHistory`、清除、关闭时落盘
- 路径、时钟、32 字节密钥由调用方传入；包内用 HKDF 加独立用途标识派生，不直接使用原始密钥
- 清除后，清除前开始的检测不得再写入：开始检测时取得一个凭据，写入时核对
- 文件损坏时改名保留并从空开始，不影响检测；不记录地址到日志
- 直连记录只与同一网络环境的记录比较
- 不许碰：其他目录。可参照 `internal/app/selections.go`、`stats_store.go`、`backup.go` 的 `hkdf` 写法
完成标准：
- [ ] `go vet ./internal/probehist && go test -race ./internal/probehist` 通过，包含 `TestProbeHistory*`
