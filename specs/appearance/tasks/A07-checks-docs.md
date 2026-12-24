# A07 检查规则和文档
指派：opus　　依赖：A03、A04、A05、A06

要做到：
- spec §6 的 `CheckDesign` 新规则，`env` 包也纳入；查出来的都改掉，不靠加 `design-ok:` 放过。
- 换色渲染测试扩到对话框、弹层、托盘面板。
- `DESIGN.md`：写清三组颜色、怎么加一种主题颜色（改哪一处、跑哪个测试）、切换动画、增强对比度的规则。`docs/design.md` 的外观和 §12 里「自定义主题」一条按现状改。

范围：
- 改：`internal/view/env/envtest/`、`internal/view/design_test.go`、为通过新规则的页面改动、`DESIGN.md`、`docs/design.md`
- 不许碰：令牌取值、布局

完成标准：
- [ ] 对每条新规则有一个「写错会被抓住」的测试
- [ ] 照 `DESIGN.md` 的步骤在副本里加一种紫色，只改一处就全部通过；加一种不合格的黄色会失败。过程写进报告
- [ ] `design-ok:` 不多于开工时的数量
- [ ] spec「验收标准」里的命令全部通过
