# T35 欢迎页：取消后返回、去掉大标题
指派：opus　　依赖：T32

背景：spec 决策 42、43，T32 留下的两处。

要做到：
- 从欢迎页打开的导入对话框（「输入链接…」，或剪贴板没有链接时转过去的），用取消、Esc、点遮罩、手机下拉或安卓返回键关掉，都回到概览的欢迎页。有未保存的修改时，先按现有规则问。在「订阅」页自己打开的导入对话框，关掉后仍留在「订阅」页。
- 回到欢迎页后，焦点在打开它的按钮上（键盘用户）。
- 手机没有订阅时，概览不显示大标题「概览」，滚动后顶栏也不出现小标题；读屏仍能知道在哪一页。标题「导入订阅」改用和参考图 `PhoneWelcome` 一致的字号级别。导入成功后大标题恢复。其他页不变，平板和桌面不变。

范围：
- 改：`internal/view/subs/dialogs.go`、`subs/page.go`；`internal/view/overview/welcome.go`、`page.go`、`phone.go`（只为这两处）；`internal/view/shell_phone.go`；`internal/view/welcome_test.go`、`internal/view/overview/welcome_test.go`、`phone_snapshot_overview_test.go`
- 不许碰：其他文件，非改不可时停下报告
- 工作区里有很多别的卡的未提交改动，已审查通过，等着提交：不要还原或整理它们

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试：每种关闭方式都回欢迎页；从「订阅」页打开的不受影响；导入途中关闭、导入成功的行为和现在一样
- [ ] 新测试：手机首次使用没有「概览」大标题，导入后有
- [ ] 快照对照 `PhoneWelcome`，浅色深色、iPhone 和安卓、360 宽英文 2 倍文字
