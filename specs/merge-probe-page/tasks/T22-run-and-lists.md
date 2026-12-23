# T22 检测流程与名单下载
指派：opus　　依赖：无
背景：默认全开之后，下载失败会在每次检测时重复 20 个请求；没有出口地址时服务一律不测；从没用过检测页的人也会被创建密钥。
依据：`spec.md` §4（流程第 ⑤ 步、停止后的说明）、§7（`locate.Kind`）、§8（下载、退避、并行）、§11（什么情况记历史）、决策 25。
范围：
- 可改：`internal/app/probe.go`、`probe_publish.go`、`probe_depth.go`、`probe_lists.go`、`probe_history.go`、`probe_stability.go` 及对应测试、`internal/iplist`、`internal/probehist`、`internal/locate/kind.go` 及测试、`internal/model/probe.go` 中名单与出口报告的字段（不含泄漏）、`internal/i18n/en_app.go`、`internal/app/watch.go` 与 `lifecycle.go` 中只与传递作废原因有关的几行。
- 不许碰：`internal/app/unlock*.go`、`reach.go`、`leak*.go`、`exits.go`、`internal/view`、`internal/app/fake`、`specs/`。
要点：
- `endProbeRuns` 要同时作废单独的泄漏检查：调用 T21 提供的 `(*Service).staleLeak(reason string)`；T21 还没写好时先不接，最后再接。直连出口的报告和服务结果换网后也要标过期。
- 退避只存在内存里即可；重启后至多多试一次。
- 名单下载中时，报告里要能看出「名单还在下载，完成后自动补全」，供界面写「初步结论」。
完成标准：
- [ ] `go test ./internal/app ./internal/iplist ./internal/probehist ./internal/locate ./internal/model ./internal/rpc/... ./internal/i18n` 通过，`go test -race -run 'Probe|List|History|Stability' ./internal/app ./internal/iplist` 通过
- [ ] 测试覆盖：没有地址时服务照常检测；全部无响应时的写法；连按三次检测不重复下载失败的名单，「立即更新」会；429 不换路径；慢速滴流被放弃且不拖住其他名单；首次检测前没有 `secret.key`；端口不可用时不记历史；换网、内核重启的说明文字
- [ ] `TestKind*`：Google Fiber、TELECOM AMAZONIA、Lawson Broadband 不是机房；Akamai Communications、Oracle Communications 仍是机房；China Telecom Cloud 仍归运营商
