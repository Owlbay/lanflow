# T05 界面与文档：待确认改动、清单未验证提示
指派：sonnet　　依赖：T03、T04
背景：spec §设计 2 的「确认 / 拒绝」入口和 §设计 4 的提示需要界面；以及文档更新。
范围：
- `internal/view/settings/configsync.go`（及手机端对应位置，参照 `databundle_phone.go`、`syncpass.go` 里对 `Locked`、`PassphraseChanged` 的展示方式）：`State == pending` 时显示一块提示：`Pending.Detail`、`Pending.Summary`，按钮「查看差异」（用 `ApplyConfigFile("", true)` 的 `Diff`，参照现有预览差异的界面）、「加载」（`ConfirmSyncFile(Pending.Hash)`）、「用本机配置覆盖文件」（`SyncConfigNow(model.SyncDirPush)`，执行前二次确认）
- spec 决策 13：`Pending.Reason == model.SyncUnverifiedLocked` 时，挂起提示里加「输入同步口令」入口（复用 `syncpass.go` 现有的解锁对话框）
- `internal/view/settings/databundle.go` 与手机端：`Data.Unverified` 非空时显示该句，提示「查看计划并确认」
- `internal/view/overview/page.go`、`phone.go`：挂起时与「输入同步口令」提示同处显示一行，点击进入设置
- `docs/config-sync.md`：spec 验收最后一条列出的内容，另写明已知限制：以后新版本加的键会让本版本判为校验码不符并挂起；锁定设备写的文件在其解锁并有下一次改动前，其他设备都会挂起；重启后第一份文件就挂起且没有加密块时，「用本机配置覆盖文件」写出的是不加密的文件（链接仍是钥匙串引用）
- i18n 英文条目放到对应的 `internal/i18n/en_view_*.go` 或 `en_configsync.go`
- 若有界面快照测试（`TestSnapshots`），按需更新并说明
- 不许碰：`internal/app/**`、`internal/syncfile/**`、`internal/model/**`
完成标准：
- [ ] `go test ./internal/view/settings ./internal/view/overview ./internal/i18n -count=1` 通过
- [ ] `go vet ./internal/view/...` 无输出
