# T03 保存时规范化规则内容
指派：opus　　依赖：T01
范围：`internal/app/rules.go` 的 `validateCustomRule`、`testTarget`、`pickTestConnState`；`internal/app/settingsio.go` 导入路径；`internal/view/rules/ruleform/**`；`internal/mcp/composite.go` 的查重；对应 i18n 与测试；说明规则写法的文档。
- 按 spec「内容规范化」表处理；对话框校验与后端一致，提示能告诉用户怎么改。
- 配置同步收到的规则（configapply、configdoc 的同步路径）只校验，不改写，也不因新增的拒绝而失败。
- 测试规则的输入同样规范化：中文域名、尾点、大小写、带或不带方括号的 IPv6；比较连接时两边都用规范形式。
- 不碰 `internal/view/rules/page.go`、`phone.go`（T02 在改）、`internal/view/probe`。
完成标准：
- [ ] 表里每一行都有用例；用 Mihomo v1.19.35 源码核对过写法
- [ ] `go test ./internal/app/... ./internal/view/rules/... ./internal/mcp ./internal/i18n` 通过
