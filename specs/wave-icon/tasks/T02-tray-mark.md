# T02 菜单栏图标
指派：sonnet　　依赖：无
背景：菜单栏（托盘）图标从燕子剪影换成扁平的三道波浪，状态靠哪几道是实的来区分；深色栏上的淡色调亮。形状、状态表、圆点和圆环的坐标都在 spec §3。
范围：
- 改 `internal/view/trayart/trayart.go`：图形换成 spec §3 的四条路径和状态表；淡色的不透明度按 `Ink.Dark` 取 0.34 或 0.38；圆环改到 spec §3 的位置和大小；删掉燕子的路径和 `markFrame`、`badgeFrame`
- 改 `internal/view/trayart/*_test.go`：`TestOldLooksStay` 的哈希按新图形更新；新增一个测试，断言已停止状态下波浪的透明度在深色栏上高于浅色栏，且分别是 0.38 和 0.34 对应的值
- 改 `docs/design.md` §7 的「图标」一段：按 spec §3 重写
- 不许碰：`internal/view/tray.go`、`internal/view/settings/menubar.go`、`scripts/icon/`、安卓资源
- 可参照：`git show 18b97e05:internal/view/trayart/trayart.go`（家燕之前的波浪画法，没有圆环）
完成标准：
- [ ] `CGO_ENABLED=0 go test -shuffle=on ./internal/view/trayart/ ./internal/view/settings/ ./internal/view/` 通过。`TestWindowsMark` 不改断言；`TestAskRing` 里「只改左下角」的断言不改，检查空心的两个取样点跟着圆环移到 (6, 32) 和 (3, 32)
- [ ] 新增的淡色测试先看它失败一次：把深色栏的值临时改回 0.34，测试失败；改回后通过
- [ ] `TRAY_PREVIEW=<一个 .png 路径> go test -run TestPreview ./internal/view/trayart/`，打开生成的图，各状态与 `specs/wave-icon/refs/menubar.png` 一致
- [ ] `git grep -n -i -E 'swallow|燕' -- internal/view/trayart docs/design.md` 无输出
- [ ] `go vet ./internal/view/...` 通过
