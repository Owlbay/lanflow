# T09 韩语译文：各页面
指派：sonnet　　依赖：T01
背景：韩语词条的四分之一，约 1070 条。译完先登记在 `pending`，用户还看不到。
范围：新建 `internal/i18n/ko_<名>.go`，对应这些 `en_<名>.go`：`view_probe`、`view_proxies`、`view_conns`、`view_netpage`、`view_rules`、`view_overview`、`view_stats`、`view_logs`、`view_subs`、`view_shell`、`view_env`、`view_tray`、`wave3`。不改其他文件。
要点：以中文为准，英文作参考；遵守 spec 术语表和语气；动词数量与类型一致，语序不同时用 `%[2]s`；不写 `|one` 词条；按钮和标签尽量不比英文长。
完成标准：
- [ ] `go test ./internal/i18n` 通过
- [ ] 所列每个文件的 key（除 `|one`）都有译文，在报告里写明条数
