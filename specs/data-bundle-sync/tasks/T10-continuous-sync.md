# T10 阶段三：data/ 接入 configsync 持续同步
指派：opus　　依赖：T04、T05
背景：迁移之后保持两端一致（决策 16），并遵循自动 / 手动同步开关。
范围：
- `internal/app/configsync.go`：在轮询中加入 `data/manifest.json` 的变化检测（大小、修改时间、1.5 秒去抖）、冲突副本（`manifest 2.json`、`data 2/`）检测、本机数据变化后约 1 秒写出
- 自动同步模式下，无冲突的单侧变化直接 Apply；有冲突时设置 `ConfigSyncStatus.Data.Conflicts`，并弹出通知和横幅；手动同步模式下只记录 Pending
- 与 `lanflow.yaml` 的扣留（held）互不阻塞
- 新测试放在 `internal/app/databundle_sync_test.go`
- 不许碰：`lanflow.yaml` 的加载和写回逻辑
完成标准：
- [ ] `go test ./internal/app -run 'DataBundleSync|ConfigSync'` 通过
- [ ] macOS VM 中完成 spec 验收第 12 条
