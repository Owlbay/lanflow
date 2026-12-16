# T03 app：lanflow.yaml 签名写入、验证加载与挂起确认
指派：opus　　依赖：T01
背景：spec §设计 2、§设计 3，是 H-1 的主体。T04 会在之后改 `configsync.go` 的 `dataSyncStep`，本卡不要动那个函数。
范围：
- `internal/app/configsync.go`、`configseal.go`、`configapply.go`：判定、挂起状态、通知、序号记录（`syncPersist.Seqs`）、写入时签名、比较改用 `Unstamped`、push 清除挂起
- `internal/model/sync.go`：`SyncStatePending`、原因码常量（`SyncUnverifiedUnsigned` 等五个，T04 也用）、`SyncPending` 类型、`ConfigSyncStatus.Pending`
- `internal/app/api.go` 新方法 `ConfirmSyncFile(hash string) (model.ConfigApplyResult, error)` 与错误 `ErrSyncPendingChanged`；`internal/app/fake/configsync.go` 的假实现；`internal/rpc/levels.go` 设为 `LevelUI`；`go generate ./internal/app/remote/...`
- i18n：英文条目加到 `internal/i18n/en_configsync.go`
- 测试：新建 `internal/app/syncintegrity_test.go`，测试名以 `SyncIntegrity`、`SyncPending`、`ConfirmSyncFile` 开头；现有 `internal/app` 的同步测试（`configsync_test.go`、`configseal_test.go` 等）若因「未设口令的外部改动不再自动加载」而失败，按 spec 改写这些测试的期望（先确认失败原因确实是这条新规则，再改），并在报告里逐条列出
- 不许碰：`dataSyncStep` 函数体、`databundle*.go`、`backup.go`、`configsecrets.go`、`internal/view/**`、`docs/**`
完成标准：
- [ ] spec 验收第 2 条通过：`go test ./internal/app -run 'SyncIntegrity|SyncPending|ConfirmSyncFile' -count=1`
- [ ] `go test ./internal/app ./internal/rpc ./internal/mcp ./internal/i18n ./internal/app/remote -count=1` 通过（worktree 没有 bin/mihomo，e2e 会跳过；不要放入 bin/mihomo）
- [ ] `go vet ./internal/app ./internal/rpc` 无输出
