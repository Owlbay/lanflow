# T27 公共层补漏
指派：opus　　依赖：T09、T10、T11、T13、T14、T15、T16、T17、T18、T19、T20、T22、T23

背景：前面各卡发现、但不在它们范围里的公共层小问题，集中在这里改。

要做到：
- `env.Btn` 支持带菜单（点一下开、再点或 Esc 关，读屏角色是菜单按钮）和悬停提示（可带快捷键）。订阅页的 `importAnchor`、代理页的 `addMenuAnchor` 和 500 毫秒的时间判断删掉，改用它；补回订阅页「全部更新」和代理页「全部测速」的 ⌘R / Ctrl+R 提示。手机页头的 `PhonePrimary` 同样适用。
- 对话框滚动区（`env/dialog.go`、`env/sheet.go` 的 `ui.Scroll`）会把贴右边的控件的焦点环裁掉一截：滚动区左右各留约 4 的内边距，再用等量负外边距抵消，两个文件加进范围，补一个测试。
- 安卓手机横屏且左右有安全区时，底栏底色没有铺满整屏：`shell_phone.go` 的 `phoneBottomBar` 用安全区左右值加负外边距和等量内边距，标签位置不变。
- `internal/view` 加 `-race` 跑一遍要约 17 分钟（当时电脑还在跑别的任务），CI 的上限是 20 分钟：测出最慢的测试，减少重复的尺寸和字号组合或拆包，降到 12 分钟以内，不减少检查的内容。
- 平板侧栏的两处小问题：英文选中「连接」且有四位数连接时名称被省略；中文放大 2 倍时数量把两个字的名称挤成竖排。改 `shell_sidebar.go`，并让 `TestShellNamesWhole` 查选中项。
- ⌘K 的「清空日志」（`palette.go`）现在立即清空、不能撤销，和 spec §6 不一致：改走日志页 `clear.go` 的撤销，成功提示「日志已清空」随之去掉。
- 代理页两处小问题：
  - `group.go` 的 `tallyOf` 在撤销等待期间仍把被删的节点算进「N 个可用」，要跳过 `p.gone` 里的节点，缓存随之失效。
  - 没选过组的用户点一次「定位当前节点」再改排序，页面就固定在当时的主代理组：`locate.go` 的 `locateNow` 在组名和当前显示的组相同时不写 `p.sel`。
- TUN 的「正在开启…」现在由设置页和概览页各记各的：在一页点了马上切到另一页，那边不显示进行中，还能再点一次；托盘和快捷键同样。把进行中的状态放到一处共用。
- 连接页平板横屏 1180 宽时仍显示「规则」列，把主机和进程挤到只剩几个字。主机列放不到 `hostWidth` 时先隐藏规则（`conns/page.go` 的 `visibleColumns`，条件加上 `spare >= hostWidth-130`），`TestColumnsFitNarrowPage` 加这个宽度。
- 网络页连通性在 360 宽手机、默认字号下：较长的网址被截断，英文两个结果只隔约 5。`netpage/sites.go` 的 `resultW` 在手机上去掉 76 的下限，两个结果之间留 8–12。
- 手机文字放大 2 倍时，页头分段控件的英文在单词中间断行（「Overvi / ew」）：`env.Segment` 放不下时可以横向滚动或换行到单词边界，不断词。
- 抓包手机列表行尾的「更多操作」读屏读不到，因为整行是一个带名称的按钮：照 `conns/phone.go` 的 `phoneRow`，把打开详情和 ⋯ 做成并列的两个按钮（`capture/phone.go`）。
- 日志页连续清空两次时，第一次还没执行完就到的新行会丢：等待撤销期间也显示 `held` 里晚于第二次清空的行，第二次清空时保留它们（`logs/clear.go`）。
- 聚合编辑器两栏布局时，保存失败的横幅在左栏滚动区里，滚下去就看不到：移到滚动区外（`subs/aggregate_left.go`、`aggregate_right.go`）。`subs/phone.go` 的 `phoneAggregates` 非空分支没人调用了，删掉。
- 手机上刚删除规则就打开「测试规则」，撤销提示会盖住对话框的「测试」按钮：手机对话框打开时提示条要让开底部按钮（`shell_toast.go`），其他带底部按钮的对话框同样。
- 规则测试结果的英文读不通（「www.google.com Hits … Rule #7」）：这里的「命中」是动词，改用带语境的键，英文写 hit（`rules/testdialog.go`、`en_view_rules.go`）。
- 安卓平板的「分应用代理」对话框不在 `sectionDialogs` 里：在 `settings/page.go` 的 `tabProxy` 分支调用 `p.appProxyDialog(c)`，从 `phone_android_ui.go` 的 `phoneAndroidAppProxy` 去掉。
- 内核镜像测速失败的原因最宽 120，平板没有悬停，看不到全文：移动端把原因放到镜像名下面单独一行（`settings/mirror.go`）。
- 当前出口不在统计数据里时，两个节点可能同色：`env/routecolor.go` 的颜色用完一轮再从头取时，先取图里没出现过的（补测试）。
- 可横滑的分段条 `env.SegmentStrip`（手机统计页的「设备 / 域名 / …」等）还是旧样式，深色下选中项比底色更深，和 `env.Segment` 相反：底色、选中滑块、圆角、高度和字号都改成和 `env.Segment` 一致，所有用到它的页一起核对截图。`env.Segmented` 同样处理，没人用就删。
- 360 宽手机、统计页选「按上传排序」或「按最近活动排序」时，「进程」每行的数字掉到第三行靠左：换行时靠右，或放进路径那一行（`stats/list.go`）。

范围：
- 改：`internal/view/env/routecolor.go`、`internal/view/stats/list.go`；`internal/view/settings/phone_android_ui.go`、`mirror.go`；`internal/view/shell_toast.go`；`internal/view/rules/testdialog.go`、`internal/i18n/en_view_rules.go`；`internal/view/capture/phone.go`；`internal/view/subs/aggregate_left.go`、`aggregate_right.go`；`internal/view/netpage/sites.go`、`phone.go`；`internal/view/env/tun.go`、`internal/view/host.go`、`internal/view/settings/proxy_tun.go`、`internal/view/settings/page.go`、`internal/view/overview/tiles.go`、`internal/view/overview/page.go`（只改 TUN 进行中状态）；`internal/view/conns/page.go`；`internal/view/env/controls*.go`、`dialog.go`、`sheet.go`、`menu.go`、`phone.go`；`internal/view/subs/page.go`、`phone.go`；`internal/view/proxies/page.go`、`phone.go`、`group.go`、`locate.go`；`internal/view/palette.go`、`shell_sidebar.go`、`shell_phone.go`；`internal/view/logs/clear.go`；以上对应的测试，以及为缩短 `-race` 时间要动的 `internal/view/*_test.go`
- 不许碰：`internal/app`；其余页面

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestButtonMenu`：点开、再点关、Esc 关后立刻回车能再打开；读屏角色和提示正确
- [ ] 新测试：滚动区里贴右边的开关，焦点环完整
- [ ] 新测试：从 ⌘K 清空日志后可以撤销
- [ ] 新测试：抓包手机列表能读到「更多操作」；连续清空两次日志不丢新行；聚合两栏布局滚到底部时保存失败，原因可见
- [ ] 新测试：TUN 切换没结束时，设置页和概览页都显示进行中，再点、用快捷键都不会启动第二次
- [ ] `grep -rnE 'importAnchor|addMenuAnchor' internal/view` 没有结果
- [ ] `go test -race ./internal/view -count=1` 的用时写进报告，不超过 12 分钟；减少的组合逐条列出，说明为什么没有少查内容
