# T08 通知权限的查询与申请
指派：opus　　依赖：T01、T02
背景：现在发第一条通知就会弹授权框。通知 spec 的投递依赖这张卡。
范围：
- 要改：`internal/platform/perm/` 的 macOS、Windows、iOS、安卓通知查询与申请
- 要改：`internal/platform/tunnel/android/kotlin/src/main/kotlin/lanflow/internal/platform/tunnel/android/Android.kt` 删掉 VPN 之后的通知申请，区分划掉与拒绝
- 要改：`internal/view/overview/` 首次连接成功后的那一行；「已关闭」标记
- 要改：spec §2.1 通知三行、§3.7、§5.2
- 要改：`internal/autostart/` 的 macOS 登录项加 `AssociatedBundleIdentifiers`
- 不许碰：发送通知的代码和通知设置页（通知 spec T04、T08）
- 参照：MyGo 的 `plugins/` 下 permissionflow
完成标准：
- [ ] 那一行关掉后不再出现，也不换地方问，有测试
- [ ] 查询不触发授权框，虚拟机里确认
- [ ] 各平台能编译
- [ ] macOS 虚拟机里，从界面拉起的服务和登录时启动的服务都能弹框并读到结果
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
