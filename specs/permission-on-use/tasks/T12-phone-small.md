# T12 手机其余各项与局域网失败提示
指派：sonnet　　依赖：T01、T02
背景：安装更新包、iCloud 不可用、电池优化说明、局域网连接失败四处。剪贴板由 dialogs/T05 做。
范围：
- 要改：`internal/platform/tunnel/android/kotlin/src/main/kotlin/lanflow/internal/platform/tunnel/android/Android.kt`、`internal/view/settings/android_update.go`：跳转前说明，返回后继续装
- 要改：`internal/view/settings/configsync.go`：iCloud 选项一直显示并说明原因
- 要改：`internal/view/settings/phone_android_ui.go`：电池优化补「锁屏后不容易断线」
- 要改：macOS、iOS 上 Lanflow 自己发起的连接（订阅下载、WebDAV）连私有地址失败时，按 spec §2.1「本地网络」提示并给「打开系统设置」
完成标准：
- [ ] 没给安装权限时不写「更新失败」，有测试
- [ ] `go test ./internal/view/...` 通过
- [ ] 只有私有地址失败才出这句，有测试
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
