# T07 复查修正：MCP 与接线测试
指派：opus　　依赖：T03、T04
背景：独立复查发现的问题，均已复现。
范围：`internal/mcp/**`、`internal/split` 的测试、`docs/agent.md`。不改 `internal/app`、`internal/view`、`internal/rpc`。

- **route_domain 不原地复用从未生效的旧规则**：已有规则按内核读法不会命中时，在最前面新增一条，旧规则保留不动，在 notes 里说明它从不命中、可以删除；只有一次写入，便于撤销。已生效的规则仍就地更新。
- **预览差异按规则实际所在位置生成**（就地更新时不要画在最前）。
- **错误文字的语言**：MCP 进程连上服务后按用户设置的语言返回规则内容的错误；读取失败时保持默认。
- 补测试：`split.NewNotices(服务)` 经 `Unwrap` 能找到 `FreshRules` 和 `RestoreCustomRules`（线上用的正是这层包装）。

完成标准：
- [ ] 每一项都有测试，在改动前的代码上失败（补的接线测试：把 Unwrap 改坏会失败）
- [ ] `go test ./internal/mcp ./internal/split/... ./internal/ctl ./internal/rpc/...` 通过
