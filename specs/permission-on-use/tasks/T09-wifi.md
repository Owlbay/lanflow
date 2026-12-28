# T09 Wi-Fi 名与手机规则
指派：opus　　依赖：T01、T02
背景：没设规则也读位置；macOS 从不申请，规则因此不生效。
范围：
- 要改：`internal/platform/netinfo/` 的 macOS、Windows、iOS 读取
- 要改：`internal/app/wifi.go`、`service.go` 里没有规则就不读
- 要改：`internal/view/settings/wifi.go`；安卓隐藏这组设置；iOS 权限声明
- 要改：spec §2.1 Wi-Fi 三行、§3.6
- 不许碰：规则的数据格式
完成标准：
- [ ] 没有规则时读取函数一次都不被调用，有测试
- [ ] 安卓上同步来的规则仍在数据里，不显示、不执行，有测试
- [ ] 各平台能编译
- [ ] iOS 回到前台时 Wi-Fi 已变，按规则切换一次，有测试
- [ ] macOS 虚拟机里，从界面拉起的服务和登录时启动的服务都能弹定位框并读到结果
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
