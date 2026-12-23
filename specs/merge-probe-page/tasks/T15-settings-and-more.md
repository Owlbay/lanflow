# T15 检测设置、更多服务、稳定性与历史的界面，并清理旧字段
指派：opus　　依赖：T13、T14
背景：spec §1、§8–§11。
范围：
- 要改：`internal/view/probe/**`、`internal/i18n/en_view_probe.go`、`internal/view/` 下检测部分的测试
- 「网段名单」一行分清未启用、下载中、更新失败、已过期、不覆盖该地址族；复测与历史按 spec §11 分地址族写事实
- 就地启用：名单、更多服务、历史的「启用」直接改设置；启用名单前写明大小与来源，Spamhaus 与 Apple 在检测设置里单独启用；清除历史要确认
- DROP 命中处与设置里写出署名、日期和版权原文
- 同时删除：`IPReport` 旧字段、`RiskInfo`、`Native*`（`internal/model/probe.go`、`internal/app/`、`internal/app/fake/`）和不再使用的英文条目
- 不许碰：其他页面、后台检测逻辑（除删除旧字段）
完成标准：
- [ ] `go build ./... && go vet ./internal/... && go test ./internal/view/... ./internal/app/... ./internal/i18n` 通过，`TestProbePageAllRows` 覆盖全部组
- [ ] 有测试断言：打开检测设置、展开任何明细都不调用检测或下载接口；关闭来源后写入设置；手机上每个开关可点区域不小于 44
- [ ] 看过检测设置和三种未启用 / 已启用状态的快照（桌面与手机）
