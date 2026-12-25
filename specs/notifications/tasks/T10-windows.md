# T10 Windows 系统通知
指派：opus　　依赖：T04
背景：气泡错过就没了，也撤不干净。
范围：
- 要改：新建 `internal/platform/notify/` 的 Windows 实现：应用标识、开始菜单快捷方式、发送、撤回、点击
- 要改：以管理员身份运行时退回气泡
- 要改：spec §7 Windows 一行
- 不许碰：`internal/view/` 除接入点外
- 参照：`main_identifier_windows.go`
完成标准：
- [ ] 点击只能打开界面，不能直接执行动作，有测试
- [ ] 卸载后不残留快捷方式
- [ ] Windows 虚拟机或 CI 产物上：发送、替换、撤回、点击直达都确认过
