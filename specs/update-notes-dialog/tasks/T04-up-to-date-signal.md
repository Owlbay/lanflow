# T04 「检查成功且没有新版本」信号与删除 found 行
指派：opus　　依赖：T01、T02
背景：spec §设计 2、6，已拍板决策 12。T02 做了 `update-check` 的 `found` 行，但 T01 的接口区分不了「没有新版本」和「静默检查失败」，所以没删。这张卡补上信号并接到 Shell。
范围：
- 要改：`internal/view/settings/update.go`（`SetOnUpToDate`；`CheckAppUpdate` 里检查成功且 `up == nil` 时调用，quiet 与否都调，出错不调）、`internal/view/settings/page.go`（只在需要放回调字段时改）、`internal/view/settings/page_test.go`；`internal/view/shell_update.go`（创建设置页时设置回调，回调里删掉 `update-check` 的第二行，注意它在后台 goroutine 上，文件操作与 `updateCheckDue` 不能互相破坏）、`internal/view/shell_update_test.go`
- 不许碰：其他文件；`CheckAppUpdate` 的签名不变
- 可参照：T01 的 `SetShowUpdateNotes` 写法；T02 在 `shell_update.go` 里写 `found` 行的代码
完成标准：
- [ ] `go test ./internal/view/settings -run 'AppUpdate|UpToDate'` 通过，新增测试覆盖：无新版本时回调被调用（quiet 和手动各一次）、出错时不调用、有新版本时不调用
- [ ] `go test ./internal/view -run 'Update'` 通过，`TestUpdateCheckDueFound` 补上：回调触发后第二行被删除、检查出错时第二行保留
- [ ] `go test ./internal/view/settings ./internal/view ./internal/i18n`、`go vet ./internal/view/...`、`GOOS=windows go build ./...`、`GOOS=linux go build ./...` 通过
