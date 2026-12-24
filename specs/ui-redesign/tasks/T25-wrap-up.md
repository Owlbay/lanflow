# T25 收尾：清理和跨页检查
指派：opus　　依赖：T01–T24、T26–T35

背景：删掉过渡代码，跨页面检查一遍大字、触控目标和增强对比度。文档由 T36 同时更新。

要做到：
- 删掉 `env.SearchFit`；`env/env.go` 里 `Kit` 接口的注释还是旧字号，改掉。
- 检查手机上没有直接用 `env.Modal` 的表单，各处没有残留 `.Menu`、`.ContextMenu`、`ui.MenuButton`、`ui.Select`。
- 删掉 `shell.go` 没人用的 `actSeg` 和 `env/phone.go` 的 `LargeTitle`。
- 删掉已不起作用的 `main.go` 里的 `VibrancySidebar`、`shell_toast.go` 里 `SidebarWidth+1` 的 `+1`（分隔线已去掉）。
- 安卓「分应用代理」对话框（`settings/phone_android_ui.go`）的搜索框浅色下白底叠白底，改成和其他对话框里的输入框一样的底色。
- 假接口（`internal/app/fake`）的导入失败原因写死了中文，英文快照里会出现中文：改走 `i18n`。
- `internal/view/phone_overview_test.go` 的 `TestPhoneHomeFits` 里 `FramePending` 判断已不起作用（窗口是隐藏的）：改回固定画两帧，删掉过时的注释。
- 托盘面板正在连接时，节点卡的标题仍写「内核未启动」，和顶部的「正在连接…」矛盾：改用连接状态的文字（`tray_panel_nodes.go` 约 37 行，是「不许碰行为」的例外，补一个测试）。
- T27、T28 留下的清理（是「不许碰行为」的例外，各补一个测试）：
  - `env.Segment` 放不下时已会自己横向滚动：删掉统计页多套一层的 `largeSegment`（`stats/list.go`、`page.go`），右端恢复渐隐和箭头。
  - `subs/phone.go` 的 `phoneAggregates` 去掉没用的参数（调用处在 `aggregate_list.go`）；同一处「新建聚合订阅」按钮在英文、文字 2 倍时超出屏幕，让文字换行或限制宽度。
  - 手机镜像测速失败的那一行是禁用按钮，原因被淡化、读屏读不到：原因用正常的错误色，并放进无障碍说明（`settings/mirror.go`）。
- 删掉没人用的 `env.SizeOverviewSide`、`env.SizeStatsChart`，以及 `internal/view/kit.go` 的 `statusColor`。
- `internal/i18n/i18n.go`、`internal/view/env/controls_snapshot_test.go` 里还用已删的「%d 个活动连接」当样例，换掉。
- `internal/view/env/env.go` 里 `ImportFirst`、`ImportNoLink` 的注释补一句：没导入就关掉也回概览。`overview/welcome.go` 的 `titleSize` 和 `shell_phone.go` 的 `fitLine` 是同一套缩放，合成 `env` 里一个函数。

范围：
- 改：`internal/view/design_test.go`（删旧检查 `designScoped`）、`internal/view/env/`、各处不再使用的旧控件；上面点名的文件；新建 `internal/view/a11y_test.go`；`main.go`（只删 `VibrancySidebar`）
- 不许碰：`docs/`、`README.md`、`DESIGN.md`、`specs/`（报告除外，T36 正在改）；除「例外」外的行为。大字、触控、对比度检查查出的界面问题可以修，逐条写进报告；要改流程或布局的，停下报告
- 界面测试过时间用 `pass`，不读图片的外壳用 `newSketch` 一类；`internal/view` 加 `-race` 的用时增加不超过 40 秒

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestLargeText`（手机 390×844、文字 2 倍，各页中英文没有横向溢出，按钮文字完整）、`TestTouchTargets`（手机和平板所有可点元素 ≥44）、`TestAllPagesHighContrast`
- [ ] `grep -rn 'designScoped' internal/view` 没有结果，`design-ok:` 不超过 25 处
- [ ] CI 用的 staticcheck（见 `.github/workflows/ci.yml`）在 darwin、windows、linux 三个目标上都没有未使用的代码
- [ ] spec「验收标准」里除模拟器以外的条目逐条跑过，附命令输出；没达到的写明原因
