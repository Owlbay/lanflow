# T23 服务判定修正
指派：opus　　依赖：T18
背景：T18 交付后，反驳核实推翻或补充了几条判据，`spec.md` §13 已改。
范围：同 T18；另可改 `internal/model/probe.go` 中 `UnlockReachable` 与 `UnlockResult.Region` 的注释。
要点：以 `spec.md` §13 现在的表格为准逐项核对，不只看差异。OpenAI、Anthropic、Gemini 的地区名单各自独立，写明来源和核对日期。
完成标准：同 T18，另加：API 与网页分流到不同地区；trace 失败、`XX`、`T1`；Google 外壳页与有结果的页面；一部授权片不可看而另一部超时（不能写「只能看到自制剧」）；跳转次数过多。
