# T07 手机外壳与「更多」
指派：opus　　依赖：T02、T03、T05

背景：新的底栏、大标题、顶栏和「更多」页，并拆分手机测试，给页面卡铺路。

要做到：
- 按 spec §9.1。两种平台都有大标题；顶栏图标按钮合在一个胶囊里，每个 44×44。
- `env.Material()` 只留给底栏形式和返回按钮用。`env/phone.go` 里其余 Material 部件先保留，等页面卡都不用了由 T25 删。
- 拆分快照时只引用、不搬动也不重复定义 T06 负责的共用函数（见 T06），不改 `probe_more_test.go`，`moreSnapshots` 继续接上。
- 「更多」行尾只写需要处理的事（错误数、异常），取现有快照数据，不新发请求。
- 页面容器的 key 和 `Shell.View` 保持一致（`"phone:"+页面`），否则切换形态会丢滚动位置。

不能丢的功能：返回顺序和安卓返回键；深链跳转；抓包「•」与「NEW」角标（移到「更多」标签，抓包优先）；iOS 上滑、安卓侧滑收起提示条；`PhoneBar`、`PhoneStack`、`PhoneSubActions` 协议。

范围：
- 改：`internal/view/shell_phone.go`、`internal/view/env/phone.go`；新建 `internal/view/phone_more.go`；`internal/view/phone_selection_test.go`；把 `internal/view/phone_test.go`、`internal/view/phone_snapshot_test.go` 按页拆到 `internal/view/phone_<页>_test.go`、`internal/view/phone_snapshot_<页>_test.go`；`docs/phone-ui.md`「外壳」一节；`internal/i18n/en_view_phone.go`、`en_phone.go`
- 不许碰：各页面的 `phone*.go`；`internal/view/shell.go`
- 参考图：`PhoneMore`、`PhoneHome`、`AndroidHome`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view -run "TestPhone|TestAndroid|TestIOS"` 通过（标签名和层级的断言改成新的）
- [ ] 新测试 `TestPhoneMoreSearch`：输入「日志」只剩日志，点了进入日志页
- [ ] 新测试 `TestPhoneTabReselect`：再点当前标签回到第一层并滚到顶
- [ ] 切换标签时文字和图标不移动（沿用 `phone_selection_test.go` 的比较方法）
- [ ] 底栏不遮住任何页的最后一行；键盘弹出时底栏隐藏
