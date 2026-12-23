# T04 MCP：规则搜索与生效判断
指派：sonnet　　依赖：T01
范围：`internal/model`（放规则类型写法对照表）、`internal/view/env/env.go`（改为转调）、`internal/mcp/search.go`、`internal/mcp/composite.go` 的生效判断；对应测试与 MCP 文档。
- `RuleTypeLabel` 和对照表移到 `internal/model`，`env.RuleTypeLabel` 保留为转调，行为不变。
- `search` 对运行时规则两种写法都能搜到，结果名用配置写法。
- `route_domain` 是否生效改为比较自定义规则 ID，不再只看 `Custom`。
- `composite.go` 里的查重由 T03 改，不要动。
完成标准：
- [ ] 内核写法的运行时规则搜索、ID 判断都有测试
- [ ] `go test ./internal/mcp ./internal/model ./internal/view/env` 通过
