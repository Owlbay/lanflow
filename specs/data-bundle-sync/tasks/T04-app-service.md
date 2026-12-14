# T04 服务层：计划、应用、导出、导入与 RPC
指派：opus　　依赖：T01、T02、T03
背景：把格式、比较和 profile 串成 spec §设计 3 的「Plan → 确认 → Apply」流程与 `.lanflow` 导出导入，并接入 RPC。
范围：
- 新建 `internal/app/databundle.go`、`internal/app/lanflowpack.go`、`internal/model/databundle.go` 及测试
- 在 `internal/model/sync.go` 中给 `ConfigSyncStatus` 加 `Data` 字段（只加字段）
- 在 `internal/rpc/levels.go` 中加 5 个方法（级别按决策 13）；运行 `go generate ./internal/app/remote` 更新 `client_gen.go`、`manifest_gen.go`；在 `internal/app/fake/` 中补 fake 实现
- 平台钩子：新建 `internal/app/datafs.go`，定义 `platformCoordinatedRead/Write` 的调用点；非 iOS 的默认实现放在新文件 `datafs_default.go`（构建约束 `!ios`），iOS 的空壳放在 `datafs_ios.go` 中先走默认逻辑，由 T08 替换
- planID 有效期 10 分钟、快照指纹、`ErrDataPlanStale`、备份到 `sync-backups/<时间>/`、本机回滚、`data-sync-state.json`
- 导出复用 `settingsio.go` 中 `ExportSettings` 生成 yaml 的逻辑（抽出内部函数可以，但不改变它的行为）
- 不许碰：`configsync.go` 的轮询（留给 T10）、`configseal.go`（留给 T05）、view 层
完成标准：
- [ ] `go test ./internal/app -run 'DataBundle|LanflowPack'` 通过，覆盖 spec 验收第 4、5 条
- [ ] `go test ./internal/rpc ./internal/app/remote ./internal/i18n` 通过
- [ ] `go vet ./internal/app ./internal/model` 无输出
