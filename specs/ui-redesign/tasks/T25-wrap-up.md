# T25 收尾：清理、无障碍、文档
指派：opus　　依赖：T01–T24、T26

背景：删掉过渡代码，跨页面检查一遍，文档与实现对齐。

要做到：
- `docs/design.md` §1 的「不做品牌化视觉」与新规范矛盾，改掉。
- 删掉 `env.SearchFit`；`env/env.go` 里 `Kit` 接口的注释还是旧字号，改掉。
- `docs/design.md` §5.1、`docs/architecture.md`、`docs/development.md`、`docs/exit-map.md`（22 行、§3.1、§5）、`docs/phone-ui.md:103` 仍写着陆地点阵、闲置摆动和循环动画，按 T08 的新画法改。
- 检查手机上没有直接用 `env.Modal` 的表单，各处没有残留 `.Menu`、`.ContextMenu`、`ui.MenuButton`、`ui.Select`。`docs/design.md` §6.4 写明确认框默认「取消」；`docs/phone-ui.md` 第 33 行的提示条位置改为底栏上方。
- 对话框滚动区（`env/dialog.go`、`env/sheet.go` 的 `ui.Scroll`）会把贴右边的控件的焦点环裁掉一截：滚动区左右各留约 4 的内边距，再用等量负外边距抵消，两个文件加进范围，补一个测试。
- 安卓手机横屏且左右有安全区时，底栏底色没有铺满整屏：`shell_phone.go` 的 `phoneBottomBar` 用安全区左右值加负外边距和等量内边距，标签位置不变。
- 删掉 `shell.go` 没人用的 `actSeg` 和 `env/phone.go` 的 `LargeTitle`；`docs/phone-ui.md` 的「各页」「测试」两节按新的标签、层级和拆分后的测试文件更新。
- `internal/view` 加 `-race` 跑一遍要约 17 分钟（当时电脑还在跑别的任务），CI 的上限是 20 分钟：测出最慢的测试，减少重复的尺寸和字号组合或拆包，降到 12 分钟以内，不减少检查的内容。
- 平板侧栏的两处小问题：英文选中「连接」且有四位数连接时名称被省略；中文放大 2 倍时数量把两个字的名称挤成竖排。改 `shell_sidebar.go`，并让 `TestShellNamesWhole` 查选中项。
- 删掉已不起作用的 `main.go` 里的 `VibrancySidebar`、`shell_toast.go` 里 `SidebarWidth+1` 的 `+1`（分隔线已去掉）。
- 文档按 T06 更新：侧栏 212、平板 214、图标栏 88，无分隔线和毛玻璃，底部只有连接状态和模式；侧栏方向键只移动焦点，回车才打开；⌘K 的变化；放大文字时的导航字号和「99+」。涉及 `docs/design.md` §4、§9、§11，`docs/features.md`、`docs/phone-ui.md`、`docs/capture.md` §7.2。
- ⌘K 的「清空日志」（`palette.go`）现在立即清空、不能撤销，和 spec §6 不一致：改走日志页 `clear.go` 的撤销，成功提示「日志已清空」随之去掉。
- `docs/design.md` §5.5、`docs/phone-ui.md` 日志页按 T17 更新：级别分段与「显示调试日志」、清空可撤销并移入 ⋯、警告和错误只用标签、类型列、手机搜索按钮。

范围：
- 改：`internal/view/design_test.go`（删旧检查）、`internal/view/env/phone.go`（删没人用的 Material 部件）、各处不再使用的旧控件；新建 `internal/view/a11y_test.go`；`docs/design.md` §4–§11（§10 界面用语写入 spec §7.1 的原则和表）、`docs/phone-ui.md`、`docs/features.md`、`docs/limitations.md`、`README.md` 里的界面说明；`docs/prototype/`（标注已过时）
- 不许碰：行为；发现行为问题时开列清单交主会话派回对应的卡
- 参照：各卡报告的「文档」一栏

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] spec「验收标准」全部条目，逐条附命令输出或截图路径
- [ ] 新测试 `TestLargeText`、`TestTouchTargets`（所有形态可点元素 ≥44，桌面除外）、`TestAllPagesHighContrast`
- [ ] `go tool staticcheck` 或 CI 用的 staticcheck v0.8.2 没有未使用代码
- [ ] 真机没验证的项写进 `docs/limitations.md`
