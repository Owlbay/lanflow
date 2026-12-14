# T11 文档
指派：sonnet　　依赖：T04
背景：用户与 agent 的说明文档。
范围：
- 新建 `docs/data-bundle.md`（目录格式、加密、冲突、平台差异、手动验证步骤）
- 在 `docs/config-sync.md` 的「同步什么，不同步什么」中加链接和一行说明
- 在 `skills/lanflow/SKILL.md` 中说明 agent 只能调用 `DataBundlePlan`（只读）
- 不许碰：代码
完成标准：
- [ ] 文档中的每个接口名都能在代码中 grep 到：`for n in DataBundlePlan DataBundleApply ExportLanflowPack ImportLanflowPackPlan ImportLanflowPackApply; do grep -rq "$n" internal || echo missing $n; done` 无输出
