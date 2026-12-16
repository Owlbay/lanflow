# T04 手机数据包页加勾选框；文档写明第一份 manifest 的来源
指派：sonnet　　依赖：T02（已完成）
背景：spec「已拍板决策」第 8、9 条。
范围：
- 要改：`internal/view/settings/databundle_phone.go`：在手机数据包页加「包含链接订阅的已下载内容」开关，与桌面共用 `p.sync.data.includeContent`（默认勾选），`dbpSyncPlan` 使用这个值；修改 `databundle_phone_test.go`；`docs/data-bundle.md`、`docs/config-sync.md` 写明后台不会自动写第一份 manifest，要在某台设备上执行一次「迁移数据到 iCloud / 同步文件夹」
- 手机上的写法参照 `phone_general.go` 和 `databundle_phone.go` 里现有的 `switchRow`；新增的用户可见文字要同步到 `internal/i18n`（桌面已有这句，复用即可）
- 不许碰：`internal/app/**`、`internal/profile/**`
完成标准：
- [ ] 新测试：手机页显示这个开关且默认打开；关掉后，`DataBundlePlan` 收到的 includeContent 为 false（可在 fake 中记录这个参数：只允许改 `internal/app/fake/databundle.go`）
- [ ] `go test ./internal/view/settings ./internal/i18n ./internal/view` 通过
