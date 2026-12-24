# A03 切换深浅色的铺开动画
指派：opus　　依赖：A01、A02

背景：用户要求点击切换时，新外观从点击处圆形铺满窗口，桌面、平板、手机都要。样品已在 iPhone 17、iPad Pro 11 模拟器上跑通：点击后 50 毫秒出现圆，每帧 16–17 毫秒，没有掉帧。

起点：`/private/tmp/claude-501/s/621243412796/scratchpad/reveal/prototype.patch`（基于 `a5c7790`）。可以参考，不要整段照搬：去掉 `LookTrace`，按 spec §4 改减少动态效果和没有显卡加速时的行为。

要做到：
- spec §4 的全部内容。
- 先换外观再保存：界面、`TopicSettings` 回来的旧值、连续点击、保存失败四者不能来回跳。
- 菜单、弹层、压暗层、搜索面板的过渡不再动颜色（§3 末段）。
- 点击设置里的分段时，旧画面里不要留下滑到一半的滑块，也不要留下因为正在保存而变淡的开关。
- `MotionLook` 写进 `DESIGN.md` 动效表。

范围：
- 改：`internal/view/env/`（新建 `lookchange.go`，`menu.go`、`sheet.go`、`tokens.go` 的动效）、`internal/view/shell.go`、`palette.go`、`settings/general.go`、`overview/phone.go`、对应测试、`DESIGN.md`
- 不许碰：`internal/app`；平时没有动画时不许多一层图层

完成标准：
- [ ] 测试：中途圆内新、圆外旧；结束后逐像素一致；滚动和输入不变；动画中点击有效；连点、转屏、开弹层、窗口隐藏、保存失败；减少动态效果和系统变化时下一帧就是新外观；旧画面被释放
- [ ] 新测试 `TestLookSwitchMatches`（spec 验收标准）
- [ ] iPhone 17、iPad Pro 11 模拟器各录两个方向，没有全白帧，报告里写帧间隔
- [ ] `go vet ./internal/...`、`go test ./internal/view/...`、`go test -race ./internal/view/env ./internal/view/settings` 通过
