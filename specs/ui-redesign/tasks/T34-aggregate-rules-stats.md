# T34 聚合、规则、统计页的调整和对话框里的卡片
指派：opus　　依赖：T14、T18、T20、T27

背景：spec 决策 33、34、35。

要做到：
- 聚合编辑器保存成功时，人还在聚合页不提示；已经切到别的页才弹一条提示。保存失败不论在哪都要看得到原因。
- 手机的聚合卡片内容改成和桌面一致：节点数和代理组数，不再写来源数和模板。
- 规则页按钮「测试…」改名「测试地址」，三端和读屏名称一致；窄处放不下时按现有规则收起。
- 统计页的分类「代理」改名「出口」；只改显示，不改保存的数据和键。
- 对话框和手机弹层里的卡片（`env.Card`、`env.InfoCard` 等）用浅灰底、不要阴影，由控件自己判断在不在对话框里，页面不用传参数。卡片里的输入框、次按钮、分段、开关和底色仍要分得清，浅色深色都看，文字对比度过 `TestTokenContrast`。所有带卡片的对话框逐个看一遍快照。

范围：
- 改：`internal/view/subs/aggregate*.go`、`subs/phone.go`；`internal/view/rules/`；`internal/view/stats/`；`internal/view/env/controls*.go`、`dialog.go`、`sheet.go`；点击这些文字的测试（`phone_rules_test.go`、`snapshot_rules_test.go`、`phone_snapshot_rules_test.go`、`i18n_test.go`、`phone_touch_test.go`、`phone_snapshot_stats_test.go`、`phone_aggregate_test.go`）；对应的 `internal/i18n/en_view_*.go`
- 不许碰：T33 的文件；颜色令牌的取值
- 不改 `copy.md`，改掉的文字在报告里列原文和新写法，由主会话更新
- `internal/view` 目录下的新测试放新文件；不读图片的外壳测试用 T29 的 `newSketch`、`newPhoneSketch`、`newTabletSketch`

完成标准（另见 spec §12）：
- [ ] 新测试：聚合保存时在页内、切走、失败三种情况的提示；对话框内外卡片底色不同
- [ ] `grep -rn '"测试…"' internal` 没有结果
- [ ] 快照对照 `Merge`、`PhoneMerge`、`Rules`、`Stats`
