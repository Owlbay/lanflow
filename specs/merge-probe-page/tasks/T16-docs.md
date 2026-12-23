# T16 文档
指派：sonnet　　依赖：T15
背景：用户文档和设计文档要与实现一致。
范围：
- 要改：`docs/design.md`（§5.9 与提到分栏的地方）、`docs/phone-ui.md`、`docs/features.md`、`docs/limitations.md`（条款未明确的来源、经节点耗时的边界、iOS 直连、IPv6 未测到的含义）、`docs/architecture.md`（新包）、`docs/service-split.md` 与 `skills/lanflow/SKILL.md` 中「agent 不能改的设置」清单（加 `Probe`）、`README.md` 的检测一句
- 以代码为准，不照抄 spec；不许碰代码、`DESIGN.md`、`CHANGELOG.md`
完成标准：
- [ ] `git grep -n 'ip-api\.com' -- internal docs` 没有输出；文档里提到的文件、函数、设置项都存在
