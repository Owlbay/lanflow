# T03 服务格展开明细
指派：opus　　依赖：T02

背景：让桌面和手机的服务格可以点开，看 T02 备好的依据。

依据：[spec.md](../spec.md) §4，决策 9、10。

范围：
- 可改：`internal/view/probe/draw.go`、`page.go`，`phone.go` 仅在手机布局需要时改；`internal/view/probe` 的测试；`internal/view/snapshot_probe_test.go`、`phone_snapshot_probe_test.go`、`phone_probe_test.go`；`internal/i18n/en_view_probe.go`
- 不许碰：`internal/app`、`internal/model`、`internal/view/env`、`report.go`、`redact.go`；`specs/`。需要改 `env` 的共用控件时停下报告
- 可参照：`draw.go` 的 `drawRow`（`CollapsibleBase`、箭头转动、焦点）和 `drawPanel`、`drawDetail`

要点：
- 格子能点开后，读屏角色会从分组变成按钮。用 `RoleGroup` 查找服务格的现有测试随之改，但读屏名称不变，不能借此放宽断言。未检测和检测中的格子仍是分组。
- 最小窗口（1000 × 680）下格子很窄，箭头不能挤掉名称，见 `TestNamesWhole` 和 `layout.tilePad`。
- 快照名以 `probe-evidence` 开头：网页出口不同、展开 Claude；展开 Netflix；过期后展开。桌面和手机各一组。

完成标准：
- [ ] `go test ./internal/view/... ./internal/i18n` 通过
- [ ] 新测试 `TestServiceDetails` 通过；`TestProbePageFits`、`TestLargeText` 加上展开状态后通过
- [ ] 按 spec 最后一条验收标准生成快照并逐张看过，没有截断、重叠，深浅色都清楚
- [ ] `go tool mygo vet .` 没有告警
