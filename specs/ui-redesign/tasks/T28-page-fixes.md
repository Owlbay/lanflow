# T28 各页补漏
指派：opus　　依赖：T09–T11、T14–T20、T22、T23

背景：各页审查时留下的小问题。互不相干，逐条做，每条配一个能在改坏后失败的测试。

要做到：
- ⌘K 的「清空日志」（`palette.go`）现在立即清空、不能撤销，和 spec §6 不一致：改走日志页 `clear.go` 的撤销，成功提示「日志已清空」随之去掉。
- 代理页两处小问题：
  - `group.go` 的 `tallyOf` 在撤销等待期间仍把被删的节点算进「N 个可用」，要跳过 `p.gone` 里的节点，缓存随之失效。
  - 没选过组的用户点一次「定位当前节点」再改排序，页面就固定在当时的主代理组：`locate.go` 的 `locateNow` 在组名和当前显示的组相同时不写 `p.sel`。
- TUN 的「正在开启…」现在由设置页和概览页各记各的：在一页点了马上切到另一页，那边不显示进行中，还能再点一次；托盘和快捷键同样。把进行中的状态放到一处共用。做法：`env.SetTUN` 自己记住进行中，进行中再调用直接忽略；两页都读它，各自的状态删掉。托盘面板（T24 正在改）不动，它也走 `env.SetTUN`，自然不会重复启动。
- 连接页平板横屏 1180 宽时仍显示「规则」列，把主机和进程挤到只剩几个字。主机列放不到 `hostWidth` 时先隐藏规则（`conns/page.go` 的 `visibleColumns`，条件加上 `spare >= hostWidth-130`），`TestColumnsFitNarrowPage` 加这个宽度。
- 网络页连通性在 360 宽手机、默认字号下：较长的网址被截断，英文两个结果只隔约 5。`netpage/sites.go` 的 `resultW` 在手机上去掉 76 的下限，两个结果之间留 8–12。
- 抓包手机列表行尾的「更多操作」读屏读不到，因为整行是一个带名称的按钮：照 `conns/phone.go` 的 `phoneRow`，把打开详情和 ⋯ 做成并列的两个按钮（`capture/phone.go`）。
- 日志页连续清空两次时，第一次还没执行完就到的新行会丢：等待撤销期间也显示 `held` 里晚于第二次清空的行，第二次清空时保留它们（`logs/clear.go`）。
- 聚合编辑器两栏布局时，保存失败的横幅在左栏滚动区里，滚下去就看不到：移到滚动区外（`subs/aggregate_left.go`、`aggregate_right.go`）。
- 规则测试结果的英文读不通（「www.google.com Hits … Rule #7」）：这里的「命中」是动词，改用带语境的键，英文写 hit（`rules/testdialog.go`、`en_view_rules.go`）。
- 安卓平板的「分应用代理」对话框不在 `sectionDialogs` 里：在 `settings/page.go` 的 `tabProxy` 分支调用 `p.appProxyDialog(c)`，从 `phone_android_ui.go` 的 `phoneAndroidAppProxy` 去掉。
- 内核镜像测速失败的原因最宽 120，平板没有悬停，看不到全文：移动端把原因放到镜像名下面单独一行（`settings/mirror.go`）。
- 360 宽手机、统计页选「按上传排序」或「按最近活动排序」时，「进程」每行的数字掉到第三行靠左：换行时靠右，或放进路径那一行（`stats/list.go`）。
- 概览的收尾：删掉 `page.go` 里没人用的 `pendingCore`、`setPending`、`run`；`exitmap.go` 约 238 行的注释去掉已删除的 `PhoneMap`；`hero.go` 的地区码（「JP」）在文字放大时不跟着放大，方块不变。
- `internal/view/phone_test.go` 约 593 行断言没有「切换外观」已经不起作用：改成打开 iOS 概览的 ⋯，断言里面没有「跟随系统」。

范围：
- 改：`internal/view/env/tun.go`、`internal/view/host.go`、`internal/view/palette.go`、`internal/view/logs/clear.go`；`internal/view/settings/page.go`、`proxy_tun.go`、`phone_android_ui.go`、`mirror.go`；`internal/view/overview/page.go`、`tiles.go`、`hero.go`、`exitmap.go`；`internal/view/proxies/group.go`、`locate.go`；`internal/view/conns/page.go`；`internal/view/netpage/sites.go`、`phone.go`；`internal/view/capture/phone.go`；`internal/view/subs/aggregate_left.go`、`aggregate_right.go`；`internal/view/rules/testdialog.go`；`internal/view/stats/list.go`；以上对应的测试；用到的 `internal/i18n` 词条
- 不许碰：`internal/app`；T27 的文件（`env` 里除 `tun.go` 外的控件、`shell_*.go`、`subs/page.go`、`subs/phone.go`、`proxies/page.go`、`proxies/phone.go`）；`internal/view/tray_panel*.go`（T24 正在改）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试：从 ⌘K 清空日志后可以撤销；连续清空两次不丢新行
- [ ] 新测试：TUN 切换没结束时，设置页和概览页都显示进行中，再点、用快捷键都不会启动第二次
- [ ] 新测试：抓包手机列表能读到「更多操作」；聚合两栏布局滚到底部时保存失败，原因可见
- [ ] `go vet ./internal/...` 和 `go test ./internal/view/... ./internal/i18n -count=1` 通过
