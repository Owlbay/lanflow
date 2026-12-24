# T20 统计页
指派：sonnet　　依赖：T06、T07、T09

背景：四个数字卡、分色柱图、维度列表。

不能丢的功能：四个时间范围；CSV / JSON 导出；重置；流量 / 请求切换；选柱与按小时下钻；全部维度；完整主机名；搜索；行菜单；程序图标。

要做到：
- 给 `env.NewRoutePalette` 传 `API.ExitRoutes()`，让同一出口在各页颜色相同；图例里「下载 / 上传」不能再用灰色深浅表示，会和「其他节点」混淆。
- 手机上时间范围的英文要短，2 倍文字时不能在词中间断行。
- 手机布局测试在 `internal/view/phone_stats_layout_test.go`（已从网络页的拆开），可以改；共用的辅助函数在 `phone_touch_test.go`，不改。

范围：
- 改：`internal/view/stats/*.go`；新建 `internal/view/stats/design_test.go`；`internal/view/snapshot_stats_test.go`、`internal/view/phone_stats_test.go`；`internal/i18n/en_view_stats.go`
- 不许碰：`internal/app/stats*.go`
- 参考图：`Stats`、`PadStats`、`PhoneStats`；柱图参照 T09 的 `traffic.go`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/stats -count=1` 通过
- [ ] 重置统计弹确认框，默认焦点在取消
