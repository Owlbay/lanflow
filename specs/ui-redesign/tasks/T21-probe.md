# T21 检测页
指派：sonnet　　依赖：T06、T07

背景：PR #163 刚重做了结构和文案，这里换样式，并按 spec §7.1 精简说明文字。开工前先读它的 `specs/merge-probe-page`。

不能丢的功能：以 PR #163 合并后的页面为准，全部保留。

范围：
- 改：`internal/view/probe/*.go`（只改样式相关的行）；新建 `internal/view/probe/design_test.go`；`internal/view/snapshot_probe_test.go`、`internal/view/phone_probe_test.go`；`internal/i18n/en_view_probe.go`
- 不许碰：检测的编排、项目名称、默认开关；`specs/merge-probe-page` 已拍板决策里写明的文字（和 §7.1 冲突时保留，写进报告交用户定）
- [copy.md](../copy.md) 的 T21 一节来自 PR #163 之前的代码，只改合并后仍存在的
- 参考图：`Probe`、`PadProbe`、`PhoneProbe`（只取卡片、行、标签的样子，不取三个分栏）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/probe -count=1` 通过
- [ ] `git diff` 里没有删除任何检测项、隐私说明或出错原因；删改的文字在报告里列出原文和现在的写法
