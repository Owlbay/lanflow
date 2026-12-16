# T01 设置页：更新说明、UpdateInfo 与安卓取说明
指派：opus　　依赖：无
背景：spec §设计 2、3。新版本状态的唯一来源在 `settings.Page.update`，这张卡给它加上更新说明，导出 Shell 要读的 `UpdateInfo` 和操作方法，并让安卓更新器从发布附件取说明。T02 依赖这里导出的接口。
范围：
- 要改：`internal/view/settings/update.go`（`Update.Notes()`、`mygoUpdate.Notes`、`UpdateInfo` / `InstallAppUpdate` / `RelaunchForUpdate` / `SetShowUpdateNotes` / `ReleasePageURL`、「关于」行在有新版本时加「查看更新内容」，桌面和手机两处）、`internal/view/settings/android_update.go`（找到 APK 后按 spec §3 取 `release-notes.md` 并校验）、`internal/view/settings/page.go`（只在需要放 `showNotes func()` 字段时改）、`internal/view/settings/page_test.go` 和安卓更新的测试文件（实现了 `Update` 的假类型都要加 `Notes()`）；英文条目放新文件 `internal/i18n/en_update_settings.go`
- 不许碰：`internal/view/*.go`（Shell，归 T02）、`.github/**`、`scripts/**`、`docs/**`、`CHANGELOG.md`
- 可参照：`androidUpdater.Check` 里 `fetchChecksums` 和 `routes` 的写法（说明文件走同样的线路和上限检查）；`checksumLineRe` 解析校验和行；`page_test.go` 的 `TestAppUpdateFlow` 假 Updater
完成标准：
- [ ] `go test ./internal/view/settings -run 'AppUpdate|AndroidUpdate|ReleaseNotes|UpdateInfo|ReleasePageURL'` 通过，包含 spec 验收里的 `TestUpdateInfoNotes`、`TestAndroidReleaseNotes`、`TestReleasePageURL`
- [ ] `go test ./internal/i18n` 通过
- [ ] `go vet ./internal/view/settings`；`GOOS=windows go build ./...`、`GOOS=linux go build ./...`、`GOOS=android GOARCH=arm64 go build ./internal/view/...` 通过
