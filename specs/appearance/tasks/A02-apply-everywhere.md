# A02 外观在每个进程和每次回到前台都生效
指派：opus　　依赖：A01

背景：系统浅色、应用选深色时，点托盘图标弹出的面板是整块浅色，因为后台服务进程从不读这个设置。

要做到：
- 按 spec §3，后台服务进程启动时和设置变化时调用 `ApplyAppearance`（`main_split.go` 的 `runService`、`background.go` 的 `applySettings`），在主线程上。
- 手机回到前台时重新应用（`main_phone.go` 的 `OnResume`）。
- 原生菜单（`tray.go`、`traycmd.go`）：延迟徽标、状态圆点、单色组图标按菜单自己的深浅取色，颜色从 `env.TokensFor` 来，分级用 `env.DelayKind`，圆点用文字类令牌。把菜单的深浅放进菜单签名和图标缓存的键：macOS 是在右键那一刻才建菜单，靠回调清缓存不够。
- 菜单栏网速文字用黑或白，不跟着 TUN 的绿色。设置里的菜单栏预览按菜单栏的真实外观画：窗口进程没有托盘，由后台进程把 `Tray.Dark()` 告诉它（`internal/rpc/windowops.go`），问不到时用现在的做法。
- Windows 托盘图标不再用系统强调色，浅色任务栏 #2B66F0、深色 #5B8CFF，浅色 TUN 绿用 #1C7A3E。≥3:1 只要求实色的波浪线，按 #F3F3F3 和 #202020 算。
- GNOME 顶栏总是深色，固定用浅色图标；只管顶栏图标，不管菜单。单独写一个判断：`XDG_CURRENT_DESKTOP` 按冒号拆开，含 GNOME 且不含 GNOME-Classic。不要借用 `sysproxy` 的识别，它把 Cinnamon、MATE 也算成 GNOME。
- 改 `docs/design.md` 里托盘图标的说明（「托盘位置」一行和后面讲图标的一段）。
- 测试里真调 `ApplyAppearance` 会一直等主线程：照现有 `notify` 字段的写法，`Background` 和 `Shell` 各加一个可替换的函数字段，`Start` / `Attach` 时为空才填真的。

范围：
- 改：`main_split.go`、`main_phone.go`、`internal/view/background.go`、`tray.go`、`traycmd.go`、`internal/view/trayart/`、`internal/view/settings/menubar.go`、`internal/view/shell.go` 里应用外观的几行、`internal/rpc/windowops.go`、对应测试、`docs/design.md`
- 不许碰：托盘面板的布局；菜单的结构和文字；不启动会接管系统代理的程序

完成标准：
- [ ] 新测试 `TestAppearanceReachesTray`：两种进程方式下，启动和改设置都会应用外观
- [ ] 测试覆盖：600–800 毫秒的节点在菜单和页面里同色；菜单栏深、菜单浅时徽标 ≥4.5:1；GNOME 用浅色图标
- [ ] `go vet ./...`、`go test . ./internal/view ./internal/rpc` 通过；`GOOS=windows`、`GOOS=linux` 的 `go vet ./internal/view/...` 通过
