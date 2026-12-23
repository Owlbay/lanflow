# T09 概览（桌面、平板）与首次使用
指派：opus　　依赖：T04、T06、T08、T13

背景：最重要的一页：连接状态、取消、错误处理都在这里。

要做到：
- 按 spec §8、§9.2。连接状态用 T06 的 `env/connstate.go`。
- 今天的流量用 `TrafficStats(StatsToday)`，页面要订阅 `TopicStats`；按最终出口分色，配色用 T01 移到 env 的函数。
- 平板用「嗅探」「抓包」两个开关代替系统代理和 TUN；安卓平板没有抓包，模式卡加宽。
- 给 `env.NewRoutePalette` 传 `API.ExitRoutes()`，让同一出口在各页颜色相同。
- 平板概览暂时写着「VPN」的行换成连接卡，竖屏 744 宽现在会截断，一并处理。
- 出口卡用 T08 做好的 `p.exitsCard(c, st, rs)`，换掉 `exitCard` 加 `routeCard`；换完后可以在 `exitmap*.go` 里删掉不再使用的 `exitCard`、`routeCard`、`routesMinH`，以及 `divider.go` 的 `mapMinWidth`，其余地图代码不动。
- 大开关的启动、停止和 `CancelStart` 都不经过 `e.Run` / `e.RunThen`（会被等待中的删除挡住）。成功提示「系统代理已关闭」删掉。
- 连接状态统一用 `env.ConnStateOf(st, mobile)`（`.Label()` 是文字，`.Kind()` 给 `env.ToneOf`）、`env.ConnReason(st)`、`env.CanCancelStart(st, api.CoreDownload())`（T06），不另写判断。
- 首次使用那一屏（`welcome.go`、`TestWelcome`）先不做，保留现在的空状态：导入后是否自动启动还在等用户决定。其余全部照做，报告里写「部分完成：欢迎页待定」。以后用 T13 导出的 `subs.ImportLink`、`ImportFile`、`CheckLink`、`PickFile`，不能在界面线程调用。

不能丢的功能：全部测速、更新订阅、重启内核；内核缺失（下载进度）、同步冲突横幅；系统代理、TUN（含权限组件引导与重装提示）；模式切换（内核停止时也能切）；实测出口；订阅用量、到期（剩余不足 7 天或已过期才显示）、更新失败；60 秒曲线及指向读数；本次累计、内存；复制终端代理命令（收进 ⋯）；直连模式说明。可拖动分隔条随新布局取消。

范围：
- 改：`internal/view/overview/page.go`、`divider.go`（删除）；新建 `internal/view/overview/hero.go`、`tiles.go`、`traffic.go`、`welcome.go`；`internal/view/overview/page_test.go`、`layout_test.go`；`internal/view/snapshot_overview_test.go`；`internal/i18n/en_view_overview.go`
- 不许碰：`internal/view/overview/globe*.go`、`exitmap*.go`（T08）、`phone.go`（T10）；`internal/view/stats`
- 参考图：`Main`、`PadHome`、`PadHomePortrait`、`Welcome`、`PadWelcome`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestConnectStates`：spec §8.1 五种状态的文字、圆点、开关位置；ing 时点击调用 `CancelStart`
- [ ] 新测试 `TestConnectOnlyStartsCore`：系统代理和 TUN 都关着时打开大开关，只调用了 `StartCore`，状态为 `idle`；点「打开系统代理」后变为「已连接」；关闭大开关后系统代理也关闭
- [ ] 新测试 `TestPortConflict`：点「换端口」后用新端口启动成功
- [ ] 新测试 `TestWelcome`：剪贴板有链接、没有链接、导入失败、导入成功后「开始连接」
- [ ] 新测试 `TestTodayTraffic`：指到 13 点的柱子显示该小时数值，移开恢复总量
- [ ] 内容区 656、788、968 三种宽度下没有截断
