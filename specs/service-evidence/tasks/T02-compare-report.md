# T02 网页出口比较、依据文字与报告
指派：opus　　依赖：T01

背景：把依据变成页面和报告共用的文字，并比较网页出口与常规出口。做完后格子下面会出现「网页从 B 出去」的说明，报告里有依据；格子还不能点开。

依据：[spec.md](../spec.md) §3、§4 中的文字规定、§5，决策 4 至 8。

范围：
- 可改：`internal/view/probe/unlock.go`、`rows.go`、`report.go`、`redact.go`，可在同目录新建 `evidence.go`；`internal/app/fake/probe.go`、`probe_all.go`、`probe_more.go`；对应测试；`internal/i18n/en_view_probe.go`
- 不许碰：`internal/view/probe/draw.go`、`page.go`、`phone.go`、`verdict.go`、`exit.go`；`internal/app` 中 `fake` 以外的文件；`specs/`
- 可参照：`exit.go` 的 `region`（怎样列出各来源的说法）；`unlock.go` 的 `reasons`

要点：
- 比较写成纯函数，输入两份报告，不读页面状态。
- 依据先放在 `row` 的新字段里供报告使用，不放进 `row.detail`：`row.opens()` 会随之变为真，而格子此时还不能点开（`page_test.go` 会逐行点开能展开的行）。由 T03 接到展开上。
- 格子下面的说明由 `draw.go` 从 `reasons(g.rows)` 取得，所以网页出口那一条也要从 `row` 里得出，不必改 `draw.go`。
- 假数据：现有各种状态都补上与结果相符的依据和相同的 `Round`；新增一种「网页出口不同」的状态，常规出口与网页出口用两个不同国家的地址。

完成标准：
- [ ] `go test ./internal/view/... ./internal/app/fake ./internal/i18n` 通过
- [ ] 新测试 `TestWebExit`、`TestWebExitChangesNothing` 通过；`TestReportRedaction` 覆盖新的假数据
- [ ] `go build ./... && go vet ./...` 通过
