# T11 代理页
指派：opus　　依赖：T04、T06、T07、T12

背景：从折叠组改为左组右节点，是桌面改动最大的一页。

要做到：
- 所选组记在 `UIState.ProxyGroupSel`（T04 加的字段，只在本机），取代展开状态；第一次为主代理组。
- 主按钮是「添加节点」；链式代理、定位当前节点收进 ⋯。删除手动节点走撤销。

不能丢的功能：搜索（跨组，没有匹配的组隐藏）；网格 / 列表；排序与隐藏超时；主组、固定 / 取消固定、「固定不可用」、停用标签；节点菜单全部项（固定、置顶、复制、测速、探测、编辑、删除、以此为落地新建链路 / 以所在代理组为入口新建链路）；`Proxies` 里没有条目的代理集合节点照常显示名字、可选、可探测，延迟写「未测」，不计入「n 个可用」；单节点测速（点延迟数字）；延迟走势；代理集合更新和健康检查；大组虚拟列表；全局模式的 GLOBAL 组；直连模式横幅；内核停止时仍显示手动节点；⌘K 定位节点；⌘R。

范围：
- 改：`internal/view/proxies/page.go`、`group.go`、`node.go`、`locate.go`、`providers.go`、`phone.go` 及测试；新建 `internal/view/proxies/design_test.go`；`internal/view/snapshot_proxies_test.go`、`internal/view/phone_proxies_test.go`、`internal/view/phone_snapshot_proxies_test.go`；`internal/i18n/en_view_proxies.go`、`en_view_phone_proxies.go`
- 不许碰：`internal/view/proxies/chains.go`、`manual_dialog.go`（T12）
- 参考图：`Proxies`、`PadProxies`、`PadProxiesPortrait`、`PhoneProxies`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/proxies ./internal/view -run "Prox|Node|Group|Locate" -count=1` 通过
- [ ] 新测试 `TestSpeedTestCancel`：按钮文字「停止 n/N」、再点取消、组标题旁的结果文字
- [ ] 新测试 `TestSortOrders`：按延迟时超时、未测排最后；按名称；回到配置顺序
- [ ] 1000 个节点的组滚动流畅：只建可见行（沿用现有虚拟列表的断言）
