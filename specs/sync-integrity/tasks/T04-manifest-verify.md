# T04 app：数据包清单签名写入、验证与防回滚
指派：opus　　依赖：T01、T03
背景：spec §设计 4（M-4）。在 T03 之后做，因为要改同一个文件 `configsync.go` 的 `dataSyncStep`，并复用 T03 加的原因码常量。
范围：
- `internal/app/databundle.go`：`writeRemote` 签名；`collectRemote` 验证并记录原因到 `dataSnap`
- `internal/app/databundle_seal.go`：`reseal` / `disable` / `restore` 等写清单处签名
- `internal/app/configsync.go` 中只改 `dataSyncStep`：清单未验证时不自动应用，通知一次，填 `DataSyncStatus.Unverified`
- `internal/model/databundle.go`：`DataSyncStatus.Unverified string`
- spec 决策 12：`internal/rpc/applyfile.go` 的 `applyFileRefuses` 在 `ConfigSyncStatus().Pending != nil` 时拒绝 agent 以非 dry run 加载同步文件本身；测试加到 `internal/rpc/guard_test.go`（fake 的 `ConfigSyncStatus` 可设置 `Pending`，必要时在 `internal/app/fake` 加设置入口）
- i18n：英文条目加到 `internal/i18n/en_databundle_sync.go`
- 测试加到 `internal/app/databundle_sync_test.go`，名称匹配 `DataBundle.*(Unverified|Rollback|ManifestMAC)`
- 不许碰：`configsync.go` 中 `dataSyncStep` 以外的部分、`backup.go`、`configsecrets.go`、`internal/view/**`、`docs/**`
完成标准：
- [ ] spec 验收第 3 条通过：`go test ./internal/app -run 'DataBundle.*(Unverified|Rollback|ManifestMAC)' -count=1`
- [ ] `go test ./internal/app ./internal/rpc ./internal/i18n -count=1` 通过；`go vet ./internal/app` 无输出
