# T01 服务端保留每个请求的依据和网页出口
指派：opus　　依赖：无

背景：现有请求已经拿到了需要的内容，判定后被丢掉。这张卡把它们放进结果，界面暂不使用，单独提交后页面没有变化。

依据：[spec.md](../spec.md) §1、§2，决策 2、3、7、11、12。

范围：
- 可改：`internal/model/probe.go`；`internal/app/unlock.go`、`unlock_judges.go`、`unlock_run.go`、`unlock_common.go`、`reach.go`；`internal/app/probe.go`、`probe_publish.go` 中与 `Round` 和传入地址判断有关的几行；对应测试；`internal/i18n/en_app.go`
- 不许碰：`internal/view`、`internal/app/fake`、`internal/ipquality`、`internal/probehist`、`unlock_data.go`、`specs/`
- 可参照：公共规则 `unmarked`（`unlock_common.go`）；公网地址判断的注入（`probe_depth.go` 用 `probePublic` 的地方）

要点：
- `TestUnlockJudges` 现有的期望值不能改。需要改才能通过，说明判定被动到了，停下报告。
- `UnlockResult` 多了切片，不能再用 `==` 比较；编译报错处改为逐字段比较。
- `writeFailure` 会重建报告，`Round` 不能在那里丢掉。

完成标准：
- [ ] `go test ./internal/app/... ./internal/model ./internal/rpc/... ./internal/i18n` 通过
- [ ] `go test -race -run 'Unlock|Reach|Probe' ./internal/app` 通过
- [ ] 新测试 `TestUnlockEvidence`、`TestUnlockEvidenceExit`、`TestUnlockRequestsUnchanged`、`TestProbeRound` 覆盖 spec 验收标准所列情况
- [ ] `go build ./... && go vet ./...` 通过
