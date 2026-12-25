# T04 文档
指派：sonnet　　依赖：T03

背景：让设计文档与新行为一致。

依据：[spec.md](../spec.md) §3 至 §5。

范围：
- 可改：
  - `docs/design.md` §5.9：示意图、「服务格」「报告」两条、「服务解锁」「更多服务」两行
  - `docs/phone-ui.md`「检测」一节：服务格可点开，耗时在明细里
  - `docs/limitations.md`：接口和 App 不回显地址，测不到它们的出口；网页出口与常规出口不同，分不清是按域名分流还是节点有多个出口
  - `specs/merge-probe-page/spec.md`：只在状态行下加一句，写明服务明细与网页出口见 `specs/service-evidence/spec.md`
- 不许碰：代码、`CHANGELOG.md`（发版时统一写）、原规格的其他内容

要点：写实际做出来的样子。与 spec 不符的地方先报告，不要照 spec 写。

完成标准：
- [ ] `grep -n '网页出口' docs/design.md docs/limitations.md` 两个文件都有结果
- [ ] `git diff --stat` 只有上面四个文件
