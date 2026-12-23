# T19 默认全部开启
指派：sonnet　　依赖：无
背景：用户 2026-12-23 要求默认全部开启。`Probe` 设置还没有随正式版发布过，旧配置里没有这一节，缺的字段会取默认值，不需要迁移。
依据：`spec.md` §8、§9、§11，决策 12。
范围：
- 可改：`internal/app/settings.go` 的默认值、`internal/model/model.go` 中 `ProbeSettings` 的注释、`internal/app/fake/fake.go` 的默认值、`internal/app/probe_lists.go` 与 `internal/app/api.go` 中说「默认关闭」的注释、`internal/app/probe_settings_test.go`、`internal/app/probe_lists*_test.go`、`internal/app/probe_history_test.go`、`internal/app/probe_*_test.go`、`internal/app/fake/*_test.go`、`README*`、`docs/` 中写明默认关闭或访问哪些站点的地方（不含 `docs/design.md`、`docs/phone-ui.md`）。
- 不许碰：`internal/app/unlock*.go`、`internal/app/reach*.go`、`internal/view`、`internal/i18n`、`specs/`。
要点：
- 没点过「开始检测」之前，新安装不下载名单、不写历史、不访问任何检测站点；这一条要有测试。
- 依赖默认值的测试改成显式设置需要的开关。测试不得因默认开启而访问公网。
- 只改 `internal/view` 之外的部分；界面测试因默认值失败的，在报告里列出，由主会话在合并界面分支时处理。
完成标准：
- [ ] `go test ./internal/app/... ./internal/model ./internal/rpc/... ./internal/syncfile` 通过
- [ ] `TestProbeDefaultsOn`：新安装和没有 `Probe` 一节的旧配置得到全部开启；用户关掉的项重启后仍是关；首次检测前没有名单下载和历史文件
