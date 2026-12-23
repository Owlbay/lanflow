# T08 泄漏检查「未确认」状态与「运营商网络」类型
指派：sonnet　　依赖：T01
背景：spec §2、§7。两处现有误判：STUN 没响应却写「正常」，运营商名称被写成住宅。
范围：
- 要改：`internal/model/checks.go`（注释）、`internal/app/leak.go`（`webrtcLeakItem` 无响应分支、`ipTypeItem` 的类型分支与失实的一句）、`internal/app/iptype.go`、`internal/locate/kind.go`、`internal/ctl/diag.go`（`LeakUnknown` 计入 `Findings`）、`internal/app/fake/fake.go` 的泄漏样例、`internal/view/probe/leak.go` 与 `report.go`（只加「未确认」的文字与灰点）、`internal/view/probe/page.go`（只让 `kindText` / `kindTagKind` 认得 `IPKindISP`），以上各处的测试和英文条目
- 不许碰：`internal/app/probe.go`、`internal/model/probe.go`、`internal/locate/probe.go`、检测页布局
- 可参照：`LeakSkipped` 的全部使用处
完成标准：
- [ ] `go test ./internal/app/... ./internal/locate ./internal/ctl ./internal/view/probe ./internal/i18n` 通过
- [ ] 有测试断言：STUN 出错时状态为 `LeakUnknown`；`ctl diag` 的 `Findings` 包含它
- [ ] `locate.Kind("AS7922", "Comcast Cable Communications, LLC")` 为 `IPKindISP`
