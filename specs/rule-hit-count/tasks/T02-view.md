# T02 规则页：按 ID 显示、持续刷新、正确跳转
指派：opus　　依赖：T01
范围：`internal/view/rules/**`（不含 ruleform）、`internal/i18n/en_view_rules.go`、`docs/design.md` 规则一节、`docs/phone-ui.md`（需要时）。
- 命中数按 `CustomID` 取，桌面和手机共用；同内容规则互不影响。
- 跳转按 `RuleMatch.CustomID` 或下标，跳转前核对目标仍是测试时那条；规则组成变化后清掉旧测试结果。
- 页面可见时进入即调用 `RefreshRules()`，之后每 10 秒一次；`Hidden()` 停止；不在界面线程阻塞。订阅 `TopicRuleHits`。
- 内核运行而读到空列表时，保留上次列表并隔几秒重试，不每帧重试。
- 手机上「刚刚」「1 分钟前」每分钟重画一次。
- 从全局搜索或统计页跳来时，清除「订阅 / 已命中 / 已停用」筛选。
- 说明文字改为「命中次数自上次加载配置起统计」，中英文、桌面、手机、文档一致。
- 守 `DESIGN.md` 与 `docs/phone-ui.md`；不碰 `internal/view/probe`、`internal/app`。
完成标准：
- [ ] spec 验收标准中界面的各条都有测试（桌面和手机），改动前会失败
- [ ] `go test ./internal/view/... ./internal/i18n` 通过；看过规则页桌面和手机快照
