# T13 接入三轮复测、历史与更多服务
指派：opus　　依赖：T06、T07、T12
背景：spec §10、§11。
范围：
- 要改：`internal/app/`（复测、历史写入、更多服务的运行；退出时落盘）、`api.go`、`internal/app/fake/probe.go`、`internal/rpc/levels.go`、`internal/app/remote/cache.go` 与生成产物、测试和英文条目
- 复测的等待期间不持有 `probeExitMu`；与 `ProbeAll` 互斥；结束本轮的各种事件同样结束复测
- 历史文件的位置按 spec §11 避开手机系统备份；过期记录定期从磁盘清理（`probehist` 的 `Prune`）
- 历史只在设置启用时写；`ClearProbeHistory` 的级别为 `LevelUI`；诊断包与反馈不含历史文件
- `ProbeAll` 在 `MoreServices` 启用时带上更多服务，结果写入 `Reach`，不混进 `Unlock`
- 不许碰：`internal/view/**`
完成标准：
- [ ] `go test ./internal/app/... ./internal/rpc/... ./internal/mcp ./internal/i18n` 与 `go test -race -run 'Probe|Reach|History' ./internal/app` 通过，包含 `TestProbeStability`
- [ ] 有测试断言：默认设置下不产生历史文件，不访问更多服务的主机；诊断包里没有历史文件
