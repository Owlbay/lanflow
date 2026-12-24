# A02 外观在每个进程和每次回到前台都生效
指派：opus　　依赖：A01

背景：系统浅色、应用选深色时，点托盘图标弹出的面板是整块浅色，因为后台服务进程从不读这个设置。

要做到：
- 按 spec §3，后台服务进程启动时和设置变化时调用 `ApplyAppearance`（`main_split.go` 的 `runService`、`background.go` 的 `applySettings`），在主线程上。
- 手机回到前台时重新应用（`main_phone.go` 的 `OnResume`）。
- 原生菜单（`tray.go`、`traycmd.go`）：延迟徽标、状态圆点、单色组图标按菜单自己的深浅取色，颜色从令牌来，分级用 `env.DelayKind`；深浅变化后重建菜单，图标缓存也清。
- 菜单栏网速文字用黑或白，不跟着 TUN 的绿色。设置里的菜单栏预览按菜单栏的真实外观画。
- Windows 托盘图标不再用系统强调色，按任务栏深浅取固定品牌色，对任务栏 ≥3:1。GNOME 顶栏总是深色，在 GNOME 上固定用浅色图标。改 `docs/design.md` §7 对应的说明。

范围：
- 改：`main_split.go`、`main_phone.go`、`internal/view/background.go`、`tray.go`、`traycmd.go`、`internal/view/trayart/`、`internal/view/settings/menubar.go`、对应测试、`docs/design.md` §7
- 不许碰：托盘面板的布局；菜单的结构和文字；不启动会接管系统代理的程序

完成标准：
- [ ] 新测试 `TestAppearanceReachesTray`：两种进程方式下，启动和改设置都会应用外观
- [ ] 测试覆盖：600–800 毫秒的节点在菜单和页面里同色；菜单栏深、菜单浅时徽标 ≥4.5:1；GNOME 用浅色图标
- [ ] `go vet ./...`、`go test . ./internal/view` 通过；`GOOS=windows`、`GOOS=linux` 的 `go vet ./internal/view/...` 通过
