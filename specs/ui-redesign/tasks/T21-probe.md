# T21 检测页
指派：opus　　依赖：T06、T07、T27

背景：PR #163 刚重做了结构和文案，这里换样式，并按 spec §7.1 精简说明文字。开工前先读它的 `specs/merge-probe-page`。

要做到：
- 内容区窄于 744 时：结论卡改为上面身份、下面四格一行（或 2×2）；两栏改为单列（出口 IP → 本机泄漏 → 稳定性与历史）；服务每行 3 格。`Touch` 为真时行高和按钮不小于 44。为此可以改布局代码。
- 一屏放不下时整页滚动，不缩小字号和行高（spec 决策 18，放宽 `specs/merge-probe-page` 决策 17，在那份 spec 的决策 17 旁注明）。
- 检测设置是否打开只用一个状态，对话框和手机推入页共用，转屏或分屏时不丢。
- 手机的出口行和整宽主按钮保留，是 spec §9 页头规则的例外。
- T06 为了在最小窗口放下「YouTube Premium」，把 `drawTile` 的内边距改成了 7，不在 spec §3.3 的刻度里：重做时换成刻度里的值，文字仍要放得下。

不能丢的功能：出口选择（含代理集合节点、找不到节点时的提示）；开始 / 重新检测 / 停止；结论卡四格与标签；各组单独重测、行内「启用」；三轮复测、历史与清除（保留确认）；名单的各种状态；过期结果变灰并写原因、泄漏提示；附加对比的域名、修复入口；报告的复制、导出、导出完整报告（要确认）；检测设置；页脚写明访问谁；⌘K「运行泄漏检查」只跑本机泄漏；代理页「探测该节点」。

范围：
- 改：`internal/view/probe/*.go`；`specs/merge-probe-page/spec.md` 决策 17 的注明；新建 `internal/view/probe/design_test.go`；`internal/view/snapshot_probe_test.go`、`internal/view/phone_probe_test.go`、`probe_test.go`、`probe_more_test.go`、`phone_snapshot_probe_test.go`，以及 `i18n_test.go` 里检测页的点击文字；`internal/i18n/en_view_probe.go`
- 不许碰：检测的编排、项目名称、默认开关；`specs/merge-probe-page` 已拍板决策里写明的文字（和 §7.1 冲突时保留，写进报告交用户定）
- 参考图：`Probe`、`PadProbe`、`PhoneProbe`（画的是旧结构：只取卡片、行、标签的样子，不取分栏、四列表格、「上次检测」和手机页头的刷新按钮）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/probe ./internal/view -run "Probe|CheckSettings|EnglishUI" -count=1` 通过
- [ ] 内容区 656 宽、中英文没有截断和重叠
- [ ] `git diff` 里没有删除任何检测项、隐私说明或出错原因；删改的文字在报告里列出原文和现在的写法
