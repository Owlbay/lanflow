# T25 收尾：清理、无障碍、文档
指派：opus　　依赖：T01–T24、T26–T35

背景：删掉过渡代码，跨页面检查一遍，文档与实现对齐。

要做到：
- `docs/design.md` §1 的「不做品牌化视觉」与新规范矛盾，改掉。
- 删掉 `env.SearchFit`；`env/env.go` 里 `Kit` 接口的注释还是旧字号，改掉。
- `docs/design.md` §5.1、`docs/architecture.md`、`docs/development.md`、`docs/exit-map.md`（22 行、§3.1、§5）、`docs/phone-ui.md:103` 仍写着陆地点阵、闲置摆动和循环动画，按 T08 的新画法改。
- 检查手机上没有直接用 `env.Modal` 的表单，各处没有残留 `.Menu`、`.ContextMenu`、`ui.MenuButton`、`ui.Select`。`docs/design.md` §6.4 写明确认框默认「取消」；`docs/phone-ui.md` 第 33 行的提示条位置改为底栏上方。
- 删掉 `shell.go` 没人用的 `actSeg` 和 `env/phone.go` 的 `LargeTitle`；`docs/phone-ui.md` 的「各页」「测试」两节按新的标签、层级和拆分后的测试文件更新。
- 删掉已不起作用的 `main.go` 里的 `VibrancySidebar`、`shell_toast.go` 里 `SidebarWidth+1` 的 `+1`（分隔线已去掉）。
- 文档按 T06 更新：侧栏 212、平板 214、图标栏 88，无分隔线和毛玻璃，底部只有连接状态和模式；侧栏方向键只移动焦点，回车才打开；⌘K 的变化；放大文字时的导航字号和「99+」。涉及 `docs/design.md` §4、§9、§11，`docs/features.md`、`docs/phone-ui.md`、`docs/capture.md` §7.2。
- `docs/design.md` §5.5、`docs/phone-ui.md` 日志页按 T17 更新：级别分段与「显示调试日志」、清空可撤销并移入 ⋯、警告和错误只用标签、类型列、手机搜索按钮。
- 文档按 T13 更新：`docs/design.md` 写删除订阅可撤销、可删当前订阅（先切换，失败则不删）、唯一的不能删，取消首次启动后不再自动启动，订阅表没有来源列，哪些成功不再提示，导入弹层的步骤和报错位置；`docs/phone-ui.md` 写右上角 ⟳ 和 ＋、卡片带 ⋯、左滑删除可撤销。
- 文档按 T22 更新：`docs/design.md` 写设置页的左侧分栏、单列卡片和页内搜索，应用栏文字，移动端「触感反馈」，TUN 切换时的「正在开启…」；`docs/phone-ui.md` 写标题下的横滑分栏（没有设置列表了）、返回直接到「更多」并清空搜索、安卓的开关行不再整行可点。
- 文档按 T19 更新（`docs/design.md` §5.7、`docs/phone-ui.md` 网络一节）：链路，放不下或放大文字时竖排；连通性放大文字时用两行；出口卡的标题、测试时间；不通写「无法访问」；删除网站可撤销；去掉「控制接口」行。
- 文档按 T09、T14、T16 更新：`docs/design.md` §5.1 的概览布局图、开关联动和页面状态表；聚合订阅的来源到代理组图、来源操作在 ⋯ 里、取消编辑有改动时确认；抓包页的解密开关卡和手机推入详情（`docs/capture.md`、`docs/phone-ui.md`）。
- 文档按 T18 更新：`docs/design.md` §5.6（分类多了「规则集」、状态菜单、列和隐藏顺序、删除可撤销）、§6.7、§6.8；`docs/phone-ui.md` 规则页的右上角按钮和两行布局。
- 文档按 T23 更新：删除覆写可撤销；覆写编辑器的「取消」直接丢弃，Esc 或点外面且有改动时才问；内核「检查更新」的结果只在行里显示；安卓平板设置里有「分应用代理」。
- 文档按 T20 更新：`docs/design.md`、`docs/phone-ui.md` 的统计页一节。
- 文档按 T10 更新：`docs/phone-ui.md` 概览一节（单列卡片、顶栏按钮、安卓外观在 ⋯、出口图在概览里）。
- 文档按 T21、T29–T34 更新：见各卡报告的「文档」一栏；`docs/phone-ui.md` 第 123 行的 `TestPhoneLooks` 已删除，改写成各测试用 `mobileLooks` 在两种外观下各跑一遍。
- `specs/merge-probe-page/spec.md` 约 78 行和 490 行仍写默认窗口一屏放下，按决策 18 改成允许滚动。
- 安卓「分应用代理」对话框（`settings/phone_android_ui.go`）的搜索框浅色下白底叠白底，改成和其他对话框里的输入框一样的底色。
- 假接口（`internal/app/fake`）的导入失败原因写死了中文，英文快照里会出现中文：改走 `i18n`。
- `internal/view/phone_overview_test.go` 的 `TestPhoneHomeFits` 里 `FramePending` 判断已不起作用（窗口是隐藏的）：改回固定画两帧，删掉过时的注释。
- 文档按 T24 更新：托盘面板顶部文字与窗口一致、启动中「再点一次可取消」、慢开关的中间态、反馈框的「放弃修改？」。
- 托盘面板正在连接时，节点卡的标题仍写「内核未启动」，和顶部的「正在连接…」矛盾：改用连接状态的文字（`tray_panel_nodes.go` 约 37 行，是「不许碰行为」的例外，补一个测试）。
- T27、T28 留下的清理（是「不许碰行为」的例外，各补一个测试）：
  - `env.Segment` 放不下时已会自己横向滚动：删掉统计页多套一层的 `largeSegment`（`stats/list.go`、`page.go`），右端恢复渐隐和箭头。
  - `subs/phone.go` 的 `phoneAggregates` 去掉没用的参数（调用处在 `aggregate_list.go`）；同一处「新建聚合订阅」按钮在英文、文字 2 倍时超出屏幕，让文字换行或限制宽度。
  - 手机镜像测速失败的那一行是禁用按钮，原因被淡化、读屏读不到：原因用正常的错误色，并放进无障碍说明（`settings/mirror.go`）。
- 文档按 T27、T28 更新：`docs/phone-ui.md` 第 86 行还写着已删除的 `env.PhoneCard`、`env.Segmented` 和分段条「最小 64」；⌘K 清空日志可撤销；TUN 切换中设置页和概览页同时显示；平板横屏连接页默认不显示规则列。
- 删掉没人用的 `env.SizeOverviewSide`、`env.SizeStatsChart`，以及 `internal/view/kit.go` 的 `statusColor`。
- `internal/i18n/i18n.go`、`internal/view/env/controls_snapshot_test.go` 里还用已删的「%d 个活动连接」当样例，换掉。

范围：
- 改：`internal/view/design_test.go`（删旧检查）、`internal/view/env/phone.go`（删没人用的 Material 部件）、各处不再使用的旧控件；新建 `internal/view/a11y_test.go`；`docs/design.md` §4–§11（§10 界面用语写入 spec §7.1 的原则和表）、`docs/phone-ui.md`、`docs/features.md`、`docs/limitations.md`、`README.md` 里的界面说明；`docs/prototype/`（标注已过时）
- 不许碰：行为；发现行为问题时开列清单交主会话派回对应的卡
- 参照：各卡报告的「文档」一栏

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] spec「验收标准」全部条目，逐条附命令输出或截图路径
- [ ] 新测试 `TestLargeText`、`TestTouchTargets`（所有形态可点元素 ≥44，桌面除外）、`TestAllPagesHighContrast`
- [ ] `go tool staticcheck` 或 CI 用的 staticcheck v0.8.2 没有未使用代码
- [ ] 真机没验证的项写进 `docs/limitations.md`
