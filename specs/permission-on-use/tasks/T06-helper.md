# T06 权限组件：取消、重装、卸载、两个内核
指派：opus　　依赖：T01、T02
背景：取消被当成错误，重装在启动时主动弹，文案让人去卸载却没有入口，换内核会断网。
范围：
- 要改：`internal/platform/helper/`（能同时登记新旧两个内核、追加登记不重启，升组件版本）
- 要改：`internal/app/switches.go`、`service.go` 的重装提醒
- 要改：`internal/view/env/tun.go`、`shell.go` 的重装提示改为概览横幅
- 要改：spec §2.1 权限组件三行、§3.3 末两段
- 不许碰：`internal/app/cores_*.go`（T07）
- 参照：`internal/platform/helper/service/install_test.go`
完成标准：
- [ ] 取消后不出现错误提示，有测试
- [ ] 旧组件遇到新应用、新组件遇到旧应用都能说清要重装，有测试
- [ ] `go test ./internal/platform/helper/... ./internal/app ./internal/view/...` 通过；本机不安装组件
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
