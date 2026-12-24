# A04 共用控件补齐：链接、多行框、代码颜色、焦点
指派：opus　　依赖：A01

要做到：
- 链接都用强调文字色：应用内动作用现有的 `env.LinkText`，打开网址的新加 `env.Link`，更新说明新加 `env.Markdown`。`ui-redesign` 的 T38 已改过颜色，这里只换控件。「关于」、反馈配置、更新说明改用它们；更新说明的主题每帧按当前外观给。
- `env.TextArea`（或同一个描边函数）：焦点、出错、增强对比度三种边与单行框一致。占位色用 `Placeholder`。聚合编辑器、抓包编辑器、设置和反馈对话框（`feedback.go`）的多行框改用它；还在直接用 `ui.TextInput` 的地方也要有占位色。
- `env.Progress`：进度条和用量条共用，页面不再直接用 `ui.Progress`。
- `env.CodeTheme`：代码编辑器和差异对比的颜色从令牌来，注释、行号、加减号 ≥4.5:1。覆写编辑、订阅编辑、同步差异共用。
- 嵌入框（编辑区、版本列表、差异框）和表格表头线用 `env` 的一个函数，增强对比度下是 `Outline`。
- 搜索命中用 `Mark`、`MarkText`。表单错误与输入框下的错误用同一个函数、同一种红。「放大」按钮和错误全文框改用现有控件。
- 选中的节点卡得到键盘焦点时，焦点环画在选中环外面。手机设置分栏的选中环用 `Ring`。

范围：
- 改：`internal/view/env/`、`shell_update_dialog.go`、`feedback.go`、`overview/tiles.go`（进度条）、`settings/`、`subs/`、`capture/`、`rules/`、`proxies/node.go` 里只为换成上面的控件；对应测试
- 不许碰：布局、文案、`internal/app`

完成标准：
- [ ] 每条至少一个测试，改坏产品代码时会失败；焦点用键盘走到控件后比较画面
- [ ] 桌面和手机、浅深、普通和增强对比度的快照看过：聚合编辑、覆写编辑和对比、更新说明、代理页
- [ ] `go vet ./internal/...`、`go test ./internal/view/...` 通过
