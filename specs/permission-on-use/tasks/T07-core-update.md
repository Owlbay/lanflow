# T07 内核自动更新不在后台弹框
指派：opus　　依赖：T06
背景：后台更新会突然要管理员密码，取消了还再弹一次，期间 TUN 已断。
范围：
- 要改：`internal/app/cores_releases.go`、`cores_switch.go`、`cores_install.go`
- 要改：`internal/view/settings/cores.go` 的「新内核已下载 · 切换…」
- 要改：spec §3.3
- 不许碰：`internal/platform/helper/`
完成标准：
- [ ] `TestCoreUpdateWaitsForUser` 通过
- [ ] 先授权再停旧内核，有顺序断言
- [ ] `go test ./internal/app ./internal/view/settings` 通过
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
