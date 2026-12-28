# T11 iOS 断开通知
指派：opus　　依赖：T04、permission-on-use/T05
背景：应用挂起后什么都发不出；用户自己关 VPN 却被当成崩溃。
范围：
- 要改：VPN 扩展与 `internal/platform/tunnel/iosvpn/`：按停止原因发本地通知，原因写进共享容器
- 要改：`internal/app/lifecycle.go` 读取原因
- 要改：spec §7 iOS 部分
- 不许碰：VPN 的授权流程
完成标准：
- [ ] 每个停止原因的处理有表驱动测试
- [ ] 用户自己关闭时没有提示
- [ ] iOS 编译通过；真机验证项写进报告
