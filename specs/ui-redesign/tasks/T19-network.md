# T19 网络页
指派：sonnet　　依赖：T06、T07

背景：概况加一条链路，其余换样式，并把手机代码从桌面文件里拆出来。

要做到：
- 移动端不出现「不经过 TUN」（`exits.go`）和「系统 DNS（TUN 接管）」（`dns.go`）。
- 手机布局测试在 `internal/view/phone_net_layout_test.go`（已从统计页的拆开），可以改；共用的辅助函数在 `phone_touch_test.go`，不改。

不能丢的功能：三个分栏并记住；重新测试；直连 / 代理两张出口卡（实测、机房、路径说明）；本机网络；代理状态每行的「更改」跳转；网站增删（删除改撤销）；DNS 查询与两种缓存清除；手机键盘弹出时结果可见；移动端代理状态显示 VPN 而不是系统代理、TUN。

范围：
- 改：`internal/view/netpage/*.go`；新建 `internal/view/netpage/phone.go`、`internal/view/netpage/design_test.go`；`internal/view/snapshot_net_test.go`、`internal/view/phone_net_test.go`；`internal/i18n/en_view_netpage.go`、`en_view_phone_net.go`、`en_view_phone_dns.go`
- 不许碰：`internal/app` 的探测；不新增任何网络请求
- 参考图：`Net`、`PadNet`、`PhoneNet`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/netpage -count=1` 通过
- [ ] 新测试：链路上没有数据的一段不显示数字，不显示 0
