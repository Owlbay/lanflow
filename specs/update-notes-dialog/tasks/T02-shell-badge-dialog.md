# T02 Shell：NEW 标记、更新内容弹窗、启动提示与「已发现」记录
指派：opus　　依赖：T01
背景：spec §设计 4、5、6。用户看得到的部分：桌面侧栏顶部的「NEW」、手机「设置」角标、更新内容弹窗（含下载进度状态切换），启动提示条改为打开弹窗，`update-check` 文件记录已发现的版本。只读 T01 导出的 `settings.Page` 接口，不改 settings 包。
范围：
- 要改：`internal/view/shell_update.go`（`CheckUpdatesAtLaunch` 的提示条、`updateCheckDue` 的 `found` 行、发现与未发现时写/删第二行、创建设置页后调用 `SetShowUpdateNotes`）、`internal/view/shell.go`（侧栏顶部那一条放胶囊；Shell 新增弹窗是否打开的字段）、`internal/view/shell_dialogs.go` 或新文件 `internal/view/shell_update_dialog.go`（弹窗）、`internal/view/shell_phone.go`（`phoneButtons` 的「设置」角标）、`internal/view/shell_test.go` 或新测试文件；英文条目放新文件 `internal/i18n/en_update_shell.go`
- 不许碰：`internal/view/settings/**`（归 T01；发现接口不够用时停下汇报，不要自己改）、`.github/**`、`scripts/**`、`docs/**`
- 可参照：`shell_dialogs.go` 里「查看详情」弹窗的 `env.Dialog` 用法；`shell_sidebar.go` 的 `searchButton`（侧栏里按钮的写法）；`phoneButtons` 里抓包角标；mygo `ui/markdown` 的 `View` 和 `Options`（`OnLink`、图片不加载要找对应选项，找不到时停下汇报）
完成标准：
- [ ] `go test ./internal/view -run 'Update|Sidebar|Phone'` 通过，包含 spec 验收里的 `TestUpdateBadgeAndDialog`、`TestUpdateBadgePhone`、`TestUpdateCheckDueFound`、`TestUpdateToastOpensDialog`
- [ ] `go test ./internal/i18n` 通过
- [ ] `go vet ./internal/view`；`GOOS=windows go build ./...`、`GOOS=linux go build ./...`、`GOOS=android GOARCH=arm64 go build ./internal/view/...` 通过
- [ ] 报告里说明胶囊在 `DragWindow` 区域内能否点击，以及最后放在哪里
