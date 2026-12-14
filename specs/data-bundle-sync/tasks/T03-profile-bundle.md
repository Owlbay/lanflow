# T03 profile 层：导出、应用数据项
指派：sonnet　　依赖：无
背景：把本地订阅、聚合订阅、模板、链接订阅内容转换为数据项明文，或反过来写回（spec §设计 1 的 kind 表、§设计 2 的 profile 部分）。
范围：
- 新建 `internal/profile/bundle.go`、`bundle_test.go`；在 `internal/profile/profile.go` 中加入三个导出方法的一行转发
- 明文 JSON 的形状严格按 spec kind 表；去掉运行时字段；`FilePath` 置空
- Vault：读取时用 `openIndexEntries`、`openAggregateSpec` 的方式解开，写入时照常 seal
- `ApplyBundleItem(it, newID)`：newID 非空时作为副本另存，名称加「（副本）」（i18n）
- 不许碰：`store.go` 中现有函数的行为
- 可参照：`store.go` 中的 `put`、`setContent`、`setAggregateSpec`、`setAggregateTemplates`，以及 `overrides.go` 中的 `legacyOverride`
完成标准：
- [ ] `go test ./internal/profile -run Bundle` 通过（含 Vault 开启时的往返）
- [ ] `go test ./internal/profile` 通过
