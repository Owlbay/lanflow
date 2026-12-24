# T22 设置：骨架与常规、代理、TUN、DNS、嗅探、高级、Agent
指派：opus　　依赖：T06、T07

背景：设置页的分栏列表、跨分栏搜索和「应用」栏，T23 在它上面填其余分栏。

要做到：
- 手机顶部横滑分栏代替原来的设置列表；从「更多 › 设置」进入时停在上次的分栏。
- 所有行用 `Kit.Row`。编辑一项用对话框或推入页，和现在一样。
- `tailscale_builtin.go` 的 Auth key 说明在移动端写「本机的安全存储」。
- 手机上是推入页、平板上是对话框的编辑界面，继续放在 `sectionDialogs`，否则窗口变窄时会消失；靠失去焦点保存的输入框，在「完成」里用 `field.take` 补存。
- 启动时和改设置时调用 `env.SetHaptics(!ui.HapticsOff)`。
- 手机顶部的横滑分栏做好后，去掉设置列表这一层：`phone_more.go` 的 `sections`、`settings`、`phoneSettingsPage`、`settingsIcons` 和「更多」里设置行的 `open`，`shell_phone.go` 随之改（这两个文件加进范围，只为此事）。保留 `phoneMore.direct`，否则「分应用代理」返回会先到「代理」。

不能丢的功能：全部现有设置项；深链 `tab#label`、`override:<id>` 和定位高亮；DNS / 嗅探 / 高级的「应用、放弃」与离开时的确认；端口占用时的行内错误；手机推入的编辑页与选择页；安卓独有项；Wi-Fi 切订阅（删除改撤销）。

范围：
- 改：`internal/view/settings/` 下 `page.go`、`search.go`、`general.go`、`proxy_tun.go`、`dns.go`、`sniffer.go`、`advanced.go`、`agents.go`、`hotkey.go`、`menubar.go`、`wifi.go`、`delay.go`、`atrust.go`、`tailscale.go`、`tailscale_builtin.go`、`feat2.go`、`dialogsize.go`、`phone.go`、`phone_general.go`、`phone_forms.go` 及对应测试；`internal/view/snapshot_settings_test.go`、`internal/view/phone_settings_test.go`；`internal/i18n/en_view_settings.go`、`en_view_phone_settings.go`、`en_view_phone_general.go`
- 不许碰：`internal/view/settings` 其余文件（T23）；设置的保存逻辑
- 参考图：`Settings`、`PadSettings`、`PhoneSettings`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/settings -count=1` 通过，`search_test.go` 仍保证每个设置项能搜到
- [ ] 新测试：搜索「外观」跨分栏显示，点了定位；没有结果时写「没有匹配的设置」，用搜索框里的清除按钮恢复
- [ ] 新测试：触感反馈开关只在移动端出现，切换后重启仍保持
