# T02 检测设置，只在本机生效
指派：opus　　依赖：T01
背景：spec §9。设置字段默认会进同步、备份、导出和 agent 可改的范围，这里要全部挡住。
范围：
- 要改：`internal/model/model.go`（`Settings.Probe`、`ProbeSettings`）、`internal/app/settings.go` 与 `internal/app/fake/fake.go` 的默认值、`internal/syncfile/doc.go` 的 `Excluded` 及其测试与 schema、`internal/rpc/agentops.go` 的 `patchLocked` 和说明、`docs/config-sync.md`
- 默认 true 的布尔不加 `omitempty`；旧配置文件没有这一段时得到默认值；存 false 重启后仍是 false
- 导入 `.lanflow`、WebDAV 恢复、同步载入都保留本机值（照 `settings.feedback.autoReport`）
- 不许碰：`internal/view/**`、`internal/app/probe.go`
完成标准：
- [ ] `go test ./internal/app/... ./internal/syncfile ./internal/rpc/... ./internal/model` 通过，包含 `TestProbeSettingsLocalOnly`
