# T26 服务层与聚合模板的文字，及两处服务层小修
指派：sonnet　　依赖：T04、T05

背景：泄漏检查的结论、服务判定的说明、聚合模板的说明不在界面代码里，按 spec §7.1 精简。

要做到：
- 按 [copy.md](../copy.md) 的 T26 一节改，英文同步。占位符的个数和顺序变了的，调用处一起改。
- 说明改为空的聚合分组，界面上不留多余的分隔点或空行；英文说明和名称相同时同样处理。
- `leak.go` 建议「开启 TUN」的那句只在 TUN 没开时出现：现在 TUN 已开也会出现，下一步是错的。
- `CancelStart` 加进 `internal/rpc/guard.go` 的 `highImpact`，和 `StopCore` 一样每个连接确认一次（spec §8.2「同 `StopCore`」）；同步 `guard_test.go`、`docs/service-split.md`。单独一个提交。
- `internal/app/android_test.go` 的 `TestAndroidNotificationThrottleAndBatteryIntervals` 改时钟变量没加锁，`-race` 下偶发失败，修掉。单独一个提交。

不能丢的功能：结论、判据、建议的下一步、失败原因；`specs/merge-probe-page` 已拍板的写法。

范围：
- 改：`internal/app/leak.go`、`internal/app/unlock_judges.go` 的文字及对应测试；`internal/app/fake/fake.go` 里相同的句子；`internal/profile/aggregate_catalog.go` 的说明及测试；显示这些说明的 `internal/view/subs/aggregate*.go`（只处理空说明）；`internal/i18n` 里对应的条目；上面点名的 `guard.go`、`guard_test.go`、`docs/service-split.md`、`android_test.go`
- 不许碰：判定逻辑；聚合生成的配置内容（分组名、规则、顺序）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/app/... ./internal/profile ./internal/i18n ./internal/view/subs ./internal/view/probe -count=1` 通过
- [ ] 新测试：TUN 已开启时，DNS 对比的建议里没有「开启 TUN」
