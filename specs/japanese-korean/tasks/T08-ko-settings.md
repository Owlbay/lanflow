# T08 韩语译文：设置
指派：sonnet　　依赖：T01
背景：韩语词条的四分之一，约 870 条。译完先登记在 `pending`，用户还看不到。
范围：新建 `internal/i18n/ko_<名>.go`，对应这些 `en_<名>.go`：`view_settings`、`settings_rest`、`view_hotkey`、`view_agents`、`view_search`、`view_phone*`、`update_*`、`tailscale*`、`atrust`、`android_ui`、`linuxdesktop`、`split`。不改其他文件。
要点：以中文为准，英文作参考；遵守 spec 术语表和语气；动词数量与类型一致，语序不同时用 `%[2]s`；不写 `|one` 词条；按钮和标签尽量不比英文长。
完成标准：
- [ ] `go test ./internal/i18n` 通过
- [ ] 所列每个文件的 key（除 `|one`）都有译文，在报告里写明条数
