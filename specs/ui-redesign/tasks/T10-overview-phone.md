# T10 概览（手机）与首次使用
指派：sonnet　　依赖：T07、T09

背景：照 T09 的部件排成单列，两种平台同一布局。

要做到：
- `exitmap_routes.go` 的 `routes(time.Time)` 参数已经没用，允许删掉它并同步 `page.go`、`phone.go` 的调用。
- 大开关的启动、停止和取消同 T09，不经过 `e.Run`。
- 手机外壳已经画大标题（T07）：删掉本页的 `env.LargeTitle` 调用和 `PhoneLargeTitle` 方法。有主按钮的页实现 `env.PhonePrimary`，外壳把它画在胶囊右边。
- 出口地图放进概览后（现在手机上暂时没有入口），删掉 `overview/phone.go` 里没人调用的 `PhoneMap`、`PhoneMapActions`。
- 连接状态统一用 `env.ConnStateOf(st, mobile)`（`.Label()` 是文字，`.Kind()` 给 `env.ToneOf`）、`env.ConnReason(st)`、`env.CanCancelStart(st, api.CoreDownload())`（T06），不另写判断。
- 概览页改完后，删掉 `internal/i18n/en_view_subs.go` 里注明 T10 的三条（该文件只许改这一处）。
- 大开关直接用 T09 的 `p.conn`、`p.tapConnect`。`phone.go` 改完后，`page.go` 里只剩它在用的 `speedChart`、`speedHoverSample`、`formatPeakScale`、`formatHoverReadout` 没人用了就删（`page.go` 只许改这一处和上面的 `routes`）。
- 首次使用的欢迎页（参考图 `PhoneWelcome`）先不做，保留现在的空状态：「导入后是否自动启动内核」还在等用户定。

不能丢的功能：VPN 授权和拒绝后的提示；连接时长；错误文字和「查看日志」；缺内核、同步横幅；安卓的外观菜单（收进 ⋯）；直连 / 代理分流速率。安卓「分应用代理」「电池」卡移到「更多」（T07）。

范围：
- 改：`internal/view/overview/phone.go`；新建 `internal/view/overview/design_test.go`；`internal/view/phone_overview_test.go`、`internal/view/phone_snapshot_overview_test.go`；`internal/i18n/en_view_phone.go` 里概览的词条
- 不许碰：T09 新建的文件（缺参数时停下报告）
- 参考图：`PhoneHome`、`PhoneHomeOff`、`PhoneHomeError`、`PhoneHomeLarge`、`PhoneWelcome`、`AndroidHome`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view ./internal/view/overview -run "Phone|Android" -count=1` 通过
- [ ] 360 宽、中英文、浅色深色没有横向溢出；文字 2 倍时小卡为单列
