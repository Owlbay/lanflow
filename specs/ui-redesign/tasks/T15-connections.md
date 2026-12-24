# T15 连接页
指派：sonnet　　依赖：T06、T07

背景：宽表格换成卡片里的表格，手机两行列表。

不能丢的功能：搜索、暂停、活动 / 已关闭、拓扑、按路由筛选、断开筛选结果 / 全部（确认）、CSV 导出、列显隐与列宽、按列排序、详情面板与宽度、行菜单、从连接添加规则、程序图标、每秒刷新、1000 行的性能。

要做到：
- 路由颜色用 `env.RouteColorsFor`，和概览、统计一致。
- 页头换成 `env.HeaderTools`，不再用 `env.SearchFit`（T15、T16 都换完后由 T25 删掉它）。加测试：英文界面最小窗口下，搜索框不窄于 160 或已收成图标。
- 手机列表加 `.TrackScroll(e.PhoneScroll(<页面>))`，最后一行之后留 `env.BarRoom(c)`，内容才不会被底栏挡住。再点「连接」标签要滚到顶：把 `env.Title(env.Conns)` 加进 `internal/view/phone_test.go` 的 `TestPhoneTabReselect`（这个文件只许改这一处）。
- `conns/page.go` 自己写的 `sidebarWidth = 200` 改用 `env.NavWidth(c)`，否则最小窗口下表格宽出 12。

范围：
- 改：`internal/view/conns/*.go`；`internal/view/colwidth/colwidth.go`；新建 `internal/view/conns/design_test.go`；`internal/view/snapshot_conns_test.go`、`internal/view/phone_conns_test.go`、`internal/view/phone_snapshot_conns_test.go`；`internal/i18n/en_view_conns.go`、`en_view_phone_conns.go`
- 不许碰：`internal/app`；`colwidth` 的 `Text`、`Weighted` 签名和结果（检测页在用）；拓扑图的布局算法（只换颜色和线宽）
- 参考图：`Conns`、`PadConns`、`PhoneConns`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/conns ./internal/view/colwidth -count=1` 通过
- [ ] 内容区 656 宽：依次隐藏规则、进程、时长；用户自己选过列时以用户的为准
- [ ] 断开单个连接：行消失，没有提示条
