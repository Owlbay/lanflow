# T04 钥匙串合并成一条
指派：opus　　依赖：T03c
背景：同步、备份、Tailscale、反馈各存各的，授权一次要弹好几回。
范围：
- 要改：`internal/app/configsync.go`、`backup.go`、`tailscale_builtin.go`、`feedback.go`、`main_secrets.go` 的密钥读写
- 要改：旧条目用到时逐条迁移（spec §3.1 方案 8、§5.3）
- 不许碰：同步文件和数据包的格式
- 参照：T03 的静默读取
完成标准：
- [ ] 迁移中断、部分读不出、重复执行都不丢数据，有测试
- [ ] 迁移完成后，除抓包私钥外只剩一条，有测试
- [ ] `go test ./internal/app/...` 通过
