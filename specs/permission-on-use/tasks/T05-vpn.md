# T05 VPN 只在点连接时申请
指派：opus　　依赖：T01、T02
背景：导入订阅、同步都会让手机弹 VPN 框；拒绝后安卓还会连弹两次。
范围：
- 要改：`internal/app/lifecycle.go`、`service.go`、`subs.go`、`manual_nodes.go`、`settingsio.go` 的自动启动
- 要改：`internal/platform/tunnel/iosvpn/`（授权与启动拆开、可取消、拒绝单独报）
- 要改：`internal/platform/tunnel/android/kotlin/src/main/kotlin/lanflow/internal/platform/tunnel/android/` 的 `Android.kt`、`LanflowTileService.kt`、`LanflowControls.kt`、两个小组件
- 要改：`internal/view/overview/hero.go`
- 要改：spec §3.2
- 要改：`internal/view/overview/guide.go` 的连接按钮、`internal/view/subs/page.go` 的 startFirst
- 不许碰：`LanflowNotices.kt` 与通知渠道（通知 spec）
- 参照：`LanflowTunnelPlugin.swift` 的 `load(create:false)`
完成标准：
- [ ] `TestVPNOnlyOnConnect` 通过
- [ ] 等待授权不计入启动时限；取消后迟到的允许不启动，有测试
- [ ] iOS 模拟器和安卓能编译
- [ ] 在系统设置里删掉 VPN 配置后，自动重启不申请授权，有测试
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
