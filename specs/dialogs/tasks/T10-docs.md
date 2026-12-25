# T10 文档与总检查
指派：sonnet　　依赖：T04～T09
背景：清单逐项核对，文档跟上。
范围：
- 要改：`docs/design.md`、`docs/phone-ui.md`、`specs/ui-redesign/spec.md` 注明被取代的三处
- 要改：全部弹窗的快照用例，名字以 `dialog-` 开头
- 不许碰：产品代码
完成标准：
- [ ] §8 每一项在报告里有结果
- [ ] 快照与 refs 对照，不一致的列出原因
- [ ] `TestDialogButtonsAtBottom`、`TestDialogCloseWords`、`TestDialogMaxTwoButtons` 覆盖全部弹窗并通过
