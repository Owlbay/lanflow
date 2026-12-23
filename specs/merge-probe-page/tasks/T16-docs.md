# T16 文档
指派：sonnet　　依赖：T15
背景：用户文档和设计文档要与实现一致。
范围：
- 要改：`docs/design.md`（§5.9 与提到分栏的地方）、`docs/phone-ui.md`、`docs/features.md`、`docs/limitations.md`（条款未明确的来源、经节点耗时的边界、iOS 直连、IPv6 未测到的含义）、`docs/architecture.md`（新包）、`docs/service-split.md` 与 `skills/lanflow/SKILL.md` 中「agent 不能改的设置」清单（加 `Probe`）、`README.md` 的检测一句
- `docs/limitations.md` 另写：手机拿不到网关，所以直连历史不统计变化次数；iOS 的不备份标记和安卓的 `no_backup` 目录没有真机验证；网段名单与 ASN 库内容更新后，同一地址的网络类型可能变化
- `docs/service-split.md` 与架构文档列出新增接口（`ProbeAll`、`StopProbe`、`ProbeStability`、`ProbeReach`、`ProbeLists`、`UpdateProbeLists`、`ProbeHistory`、`ClearProbeHistory`，级别「仅界面」）
- `docs/design.md` §5.9 写五个分组、行尾的「启用 / 开始 / 重测」和检测设置；`docs/phone-ui.md` 写检测设置是推入页、开关整行可点、离开时收起出口列表
- 历史规划类文字（`docs/advanced.md`、`docs/prototype/`）不改
- 以代码为准，不照抄 spec；不许碰代码、`DESIGN.md`、`CHANGELOG.md`
完成标准：
- [ ] `git grep -n 'ip-api\.com' -- internal docs` 没有输出；文档里提到的文件、函数、设置项都存在
