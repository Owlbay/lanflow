# T02 检测页手机布局与泄漏结果面板
指派：opus　　依赖：T01
背景：spec §设计 2，以及 §5 的「泄漏检查结果」。
范围：
- 要改：`internal/view/probe/**`、`internal/i18n/en_view_probe.go`、`internal/view/phone_test.go`（检测部分）、`docs/phone-ui.md` 与 `docs/design.md` 的检测段落
- 不许碰：`internal/view/env/**`、`internal/app/**`
- 可参照：`netpage.Page.PhoneActions`（`env.PhoneBar`）；`settings/phone_forms.go` 的选择页
完成标准：
- [ ] `TestPhoneProbeTabsStay` 通过，检测页没有小于 44 的可点元素
- [ ] 桌面泄漏结果面板高度随内容，展开全部明细时在面板内滚动
- [ ] `go test ./internal/view/probe ./internal/view ./internal/i18n` 通过
