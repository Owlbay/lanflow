# T06 规则类型统一写法
指派：sonnet　　依赖：T04、T05
背景：spec §设计 5 末行。三个页面共用一个转换函数。
范围：
- 要改：`internal/view/env/env.go`（新增 `RuleTypeLabel`）、`internal/view/conns/rows.go`、`internal/view/stats/page.go`（`label`）、`internal/view/rules/page.go`（类型单元格与搜索）、相关测试（`topology_graph_test.go` 的断言改为 GEOSITE）
- 不许碰：`internal/model/**`、日志页（保持内核原文）
- 可参照：`conns/rows.go` 的 `ruleName`
完成标准：
- [ ] `TestRuleTypeLabel` 通过；搜索 `geosite` 与 `GeoSite` 都能命中
- [ ] `go test ./internal/view/...` 通过
