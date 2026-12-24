# A06 启动画面
指派：opus　　依赖：A03

要做到：
- spec §5 的双色底。
  - iOS：`mygo.json` 的 `ios.infoPlist` 写 `UILaunchScreen`；`scripts/build-ios.sh` 在签名前用 `actool` 把双色资源和应用图标一起编进 `Assets.car`。图标照框架的做法缩到 1024 并铺白底（`cmd/mygo/ios.go` 的 `opaqueImage`、`compileAssets`）。
  - 安卓：`android.splash` 加自己 Kotlin 库的 `values-night`。
- iOS 首帧前的空白：插件在窗口出现时按存下的外观设好 `overrideUserInterfaceStyle` 和根视图底色；`main_phone.go` 的 `WindowOptions` 给 `BackgroundColor: "light-dark(…)"`，用测试保证与令牌 `Bg` 相同。场景重连后外观不丢。
- `ApplyAppearance` 时把设置存进插件。插件调用在应用启动前会崩溃，也不能在主线程上：只在 iOS、用另一个 goroutine 调，不等结果，写进去的总是最后一次的值。插件读不到值时跟随系统。

范围：
- 改：`mygo.json`、`scripts/build-ios.sh`、`main_phone.go`、`internal/platform/tunnel/iosvpn/`、`internal/platform/tunnel/android/` 的启动画面资源、`internal/view/shell.go` 的 `ApplyAppearance`（只加一行调用）、对应测试
- 不许碰：隧道和 VPN 的逻辑；不升级依赖，不下载

完成标准：
- [ ] iPhone 17 模拟器冷启动录屏，从启动画面消失后的第一帧算起：系统浅、应用深没有浅色帧；系统深、应用浅没有深色帧
- [ ] 断开场景后重连外观不变（做不到就写明怎么试的）
- [ ] `assetutil --info` 能看到 `AppIcon`，以及启动底色的普通和深色两个值；安卓资源有浅、深两个值，没条件完整构建就写明
- [ ] `go vet ./...`、`go test . ./internal/platform/... ./internal/view` 通过
