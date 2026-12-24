# T33 连接、抓包、网络页的调整
指派：opus　　依赖：T15、T16、T19、T28

背景：spec 决策 23、25、27、30、31、41。

要做到：
- 连接页：放不下表格最小宽度加详情面板时，详情盖在表格右侧（有阴影，可关，Esc 关），表格宽度不变、没有横向滚动条；放得下时仍并排。被盖住的行仍能用键盘选中并滚进可见处。
- 抓包页变窄时依次隐藏：耗时、大小、时间、程序。用户自己选过显示哪些列的，按用户的。
- 网络页：链路「节点 → 互联网」用连通性里能通的网站中延迟最小的一个，读屏说明写出是哪个站；全都不通才写「无法访问」；还没测过不写。
- 网络页：删掉「CF 机房」一行及只为它服务的 `coloElsewhere`、测试和词条。
- 「无法访问」的英文改成「Failed」：英文、360 宽手机上 `www.google.com`、`www.cloudflare.com` 完整。仍放不下就在报告里写差多少，不另想办法。
- 核对代理页：没有保存过视图的，桌面和平板默认网格；保存过的不变。不对就改，对就补一个测试。

范围：
- 改：`internal/view/conns/`、`internal/view/capture/list.go`（和列有关的测试）、`internal/view/netpage/`、`internal/view/proxies/`（只为默认视图）；`internal/view/phone_net_test.go`；`internal/i18n/en_view_netpage.go`、`en_view_conns.go`
- 不许碰：`capture/page.go`（T30）
- 不改 `copy.md`，改掉的文字在报告里列原文和新写法，由主会话更新
- `internal/view` 目录下的新测试放新文件；不读图片的外壳测试用 T29 的 `newSketch`、`newPhoneSketch`、`newTabletSketch`

完成标准（另见 spec §12）：
- [ ] 新测试：1000×680 打开连接详情，没有横向滚动，最后一行完整可见
- [ ] 新测试：抓包列隐藏顺序；链路在第一个网站不通时用最快的一个；代理页默认视图
- [ ] 快照对照 `Conns`、`Capture`、`Net`
