# A06 启动画面、安卓小组件和通知图标
指派：opus　　依赖：A02

要做到：
- spec §5。iOS 的双色底：`mygo.json` 的 `ios.infoPlist` 写 `UILaunchScreen`，`scripts/build-ios.sh` 在签名前把双色资源编进 `Assets.car`，不能丢掉应用图标。安卓的双色底：`android.splash` 加自己 Kotlin 库的 `values-night`。
- iOS 插件：窗口出现时按存下的外观设好 `overrideUserInterfaceStyle` 和底色；`ApplyAppearance` 时把设置存进去。场景重连后外观不丢。
- 安卓 10、11 的小组件：系统换深浅色后，文字和底色不能一个新一个旧。
- 小组件里低于 4.5:1 的文字、低于 3:1 的图标改成令牌的对应值；加一个 Go 测试核对 `colors.xml` 与 `tokens.go`。
- 安卓的事件通知用波浪线小图标，不是实心方块。

范围：
- 改：`mygo.json`、`scripts/build-ios.sh`、`internal/platform/tunnel/iosvpn/`、`internal/platform/tunnel/android/`、`internal/view/shell.go` 的 `ApplyAppearance` 和 `systemNotify`、对应测试
- 不许碰：隧道和 VPN 的逻辑；不升级依赖，不下载；小组件的布局

完成标准：
- [ ] iPhone 17 模拟器：系统浅、应用深，冷启动录屏，启动画面结束后没有亮帧；系统深、应用浅同样；断开场景后重连外观不变（做不到就写明怎么试的）
- [ ] `aapt2` 或 Gradle 能确认安卓资源有浅、深两个值；没条件完整构建就写明
- [ ] `go vet ./...`、`go test ./internal/platform/... ./internal/view` 通过
