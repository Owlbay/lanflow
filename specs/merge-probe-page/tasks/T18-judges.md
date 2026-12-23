# T18 服务判定要有证据
指派：opus　　依赖：无
背景：真实出口上，Claude 的人机验证被说成「地区不支持」，Netflix 仅自制剧会被说成完整解锁，多数地区标记在 256 KB 之后读不到，5xx 和 429 一律写成不可用。
依据：`spec.md` §13（通用规则与逐项表）、§10（更多服务）、决策 22、23。
范围：
- 可改：`internal/app/unlock.go`、`internal/app/reach.go`（可再拆出 `internal/app/unlock_*.go`，如判定表、地区名单）、对应的 `*_test.go`、`internal/i18n/en_app.go`（以及 `en_common.go` 中因此不再使用的条目）、`internal/app/probe.go` 中只与「服务检测怎样发请求、计时」有关的几行、`docs/` 中描述判定规则的段落（不含 `docs/design.md`、`docs/phone-ui.md`）。
- 不许碰：`internal/view`、`internal/app/fake`、`internal/model`、默认值、`specs/`。
要点：
- 两组服务共用一套公共判定；各服务只写自己的证据。末尾分支一律是「无法判断」。
- 每个请求单独的读取上限和停止条件；读到所需标记就关闭连接。停止标记可能跨两次读取的边界。正文截断或中断要让判定函数知道。
- 同一服务的请求并行；5xx 只重试一次；结果的顺序、`onResult`、停止和本轮编号的语义不变。并行后的并发连接数不能让慢节点整体变差，说明取值理由。
- 两组都不带 Cookie Jar。
- Gemini 的官方支持名单取自 https://support.google.com/gemini/answer/13575153 ，写明核对日期；自动测试不访问公网。
- 说明文字简短、平实，中英文都有；不写「完整解锁」。
完成标准：
- [ ] `go test ./internal/app/... ./internal/i18n` 通过，`go test -race -run 'Unlock|Reach|Probe' ./internal/app` 通过，`go vet ./internal/app/...` 通过
- [ ] `TestUnlockJudges*`：每项服务覆盖可用、不可用、部分（有判据的）、需要验证、限流、403、503、200 但内容不符（如网络登录页）、正文截断；后五种不得得出可用或不可用
- [ ] 标记放在 256 KB 之后仍能读到，且读到后不再下载（测试服务器能看到连接提前关闭）
- [ ] 样本按真实页面的结构精简，不提交整页，不含任何真实 IP 或标识
