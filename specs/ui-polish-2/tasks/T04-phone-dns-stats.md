# T04 DNS 查询、统计维度与本机网络卡片
指派：sonnet　　依赖：T01
背景：spec §设计 4，以及 §5 的「本机网络卡片」。
范围：
- 要改：`internal/view/netpage/dns.go`、`status.go`、`internal/view/stats/phone.go`、`stats/page.go`（只改图表标题的手机分支）、`docs/design.md` 的网络线框图
- 不许碰：`internal/view/env/**`；`kvGrid` 被出口卡共用，不改它
- 可参照：`env.ActionRow` 在设置页的用法
完成标准：
- [ ] DNS 与统计页没有小于 44 的可点元素，两种外观、中英文
- [ ] 本机网络卡片一行一对，英文最小窗口的 IPv6 值不截断
- [ ] `go test ./internal/view/netpage ./internal/view/stats ./internal/view` 通过
