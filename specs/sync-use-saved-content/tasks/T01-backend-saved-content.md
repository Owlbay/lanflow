# T01 后台：同步来的订阅优先使用数据包内容，并沿用保存时间
指派：opus　　依赖：无
背景：spec §设计 1（后台默认值）、§2、§3。这是本次改动的核心：新订阅到达时判断要不要立即下载、记录「等待同步内容」、应用内容时写入 UpdatedAt、自动更新跳过等待中的订阅。涉及并发与锁顺序。
范围：
- 要改：`internal/app/configapply.go`（`fresh` 的处理）、`internal/app/databundle.go`（应用 content 后写 UpdatedAt、设为当前订阅、结束等待；第一次写 manifest 时默认 includeContent）、`internal/app/configsync.go`（`dataSyncStep` 用到的默认值）、`internal/app/subs.go`（`runAutoUpdates` 跳过等待中的订阅）、`internal/profile/bundle.go` 或 `store.go` 新增 `SetSubscriptionUpdatedAt`，并在 `internal/profile/profile.go` 加转发；新增测试，可以新建 `internal/app/syncedcontent_test.go`
- 不许碰：`internal/view/**`、`docs/**`、数据包文件格式（`internal/syncfile` 只读）
- 可参照：`downloadSynced`（设为当前订阅的写法）、`dataApplier.useItem` 和 `guardApply`、`configseal_test.go` 里的 `sealedDevice` 和 `secondDevice`（两台设备的测试写法）、`databundle_test.go`
完成标准：
- [ ] `go test ./internal/app -run 'SyncedContent|DataBundle|ConfigSync|Seal' -short` 通过，包含 spec 验收标准中列出的 5 个新测试
- [ ] `go test ./internal/profile -run 'Bundle|UpdatedAt'` 通过
- [ ] `go vet ./internal/app ./internal/profile` 通过；`GOOS=windows go build ./...`、`GOOS=linux go build ./...` 通过
