# T14 聚合订阅
指派：sonnet　　依赖：T06、T07、T13

背景：列表换新样式，下面加一张来源 → 处理 → 代理组的图，编辑器只换控件。

要做到：
- 手机上编辑器的标题两种平台都用完整的「聚合订阅」，去掉 `aggregate_phone.go` 的 `PhoneSub` 里 `env.Material()` 的分支：返回按钮只有图标，只写「新建」「编辑」看不出在编辑什么。
- 桌面聚合列表用 `p.kept(...)` 过滤待撤销的项，菜单删除改用 `p.deleteItem(m, s)`；手机聚合列表 T13 已经换好。

不能丢的功能：来源四种、模板、节点搜索 / 排序 / 隐藏 / 批量改名、中转、分流组、服务模块、自定义规则、规则顺序、基础 YAML、预览与 YAML、快捷 / 高级、存为模板、未保存提醒、手机底部固定的「生成 / 保存」；首个聚合保存后内核没启动时说明原因。删除聚合和模板走撤销；放弃未保存修改仍要确认。

范围：
- 改：`internal/view/subs/aggregate*.go` 及测试；新建 `internal/view/subs/design_test.go`（检查整个包）；`internal/view/snapshot_aggregate_test.go`、`internal/view/phone_aggregate_test.go`；`internal/i18n/en_aggregate*.go`
- 不许碰：`internal/view/subs/page.go`、`dialogs.go`、`phone.go`；聚合的生成逻辑；`docs/aggregate.md` 描述的流程
- 参考图：`Merge`、`PadMerge`、`PhoneMerge`；参照 T13 的订阅列表

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/subs -run Aggregate -count=1` 通过
- [ ] 编辑器在 656 宽下左右两栏改为切换显示，没有截断
