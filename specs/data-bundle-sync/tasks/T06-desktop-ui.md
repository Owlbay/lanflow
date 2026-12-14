# T06 桌面设置页：迁移、导出、导入与冲突确认对话框
指派：sonnet　　依赖：T04
背景：给 macOS、Windows、Linux 桌面端加入口和确认界面（spec 目标 1–3、§设计 3 第 4 步的分组展示）。
范围：
- 新建 `internal/view/settings/databundle.go`（对话框与计划列表）及 `databundle_test.go`；在 `configsync.go` 中只加入口按钮和横幅那几行
- 入口：「迁移数据到 iCloud / 同步文件夹」（勾选项「包含链接订阅的已下载内容」）、「导出 .lanflow…」（口令，或明文二次确认）、「导入 .lanflow…」
- 计划对话框：按冲突、上传、下载、删除、一致、有问题分组；逐项三选一，另有批量选项；冲突项未选择时「确认」按钮不可用
- Linux 不显示 iCloud 入口（`detectICloudDir` 返回空即可判断）
- 文字放在新文件 `internal/i18n/en_databundle_ui.go`
- 可参照：`configsync.go` 中的 `syncChoiceDialog`、`pickSyncImportFile`，`syncpass.go` 中的口令输入框
- 不许碰：手机端文件 `phone*.go`
完成标准：
- [ ] `go test ./internal/view/settings -run DataBundle` 通过（计划分组、禁用状态）
- [ ] `go test ./internal/i18n` 通过
- [ ] macOS VM 中完成 spec 验收第 10、11 条的可观察行为
