# T18 规则页
指派：opus　　依赖：T06、T07、T13

背景：桌面表格、自定义规则和手机列表统一，删除改撤销。

要做到：
- 手机列表加 `.TrackScroll(e.PhoneScroll(<页面>))`，最后一行之后留 `env.BarRoom(c)`，内容才不会被底栏挡住。

不能丢的功能：三类筛选加规则集；测试地址并跳到命中的规则；添加、编辑、上移、下移；命中数每 10 秒更新、按 ID 对应；按序号或命中排序；订阅规则停用 / 恢复、恢复全部；自定义规则被停用时的标记和恢复；规则集更新；大规则表虚拟列表。

范围：
- 改：`internal/view/rules/*.go`、`internal/view/rules/ruleform/*.go`；新建 `internal/view/rules/design_test.go`；`internal/view/snapshot_rules_test.go`、`internal/view/phone_rules_test.go`；`internal/i18n/en_view_rules.go`
- 不许碰：`internal/app` 的规则读写与内容规范化
- 参考图：`Rules`、`PadRules`、`PhoneRules`；撤销参照 T13

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/rules/... -count=1` 通过
- [ ] 新测试 `TestUndoDeleteRule`：撤销后顺序不变、内核没有重载过；删除后马上移动另一条，先提交删除再移动
- [ ] 内容区 656 宽依次隐藏最近命中、类型
