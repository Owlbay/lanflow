# T08 通知设置与首次关窗
指派：opus　　依赖：T04、T12、dialogs/T01
背景：开关显示实际效果；关窗前问一次，不再用系统通知。
范围：
- 要改：`internal/view/settings/general.go`、`phone_general.go`、`phone_android_ui.go`
- 要改：`internal/view/shell.go`、`main_split.go`、`main.go` 的关窗流程
- 要改：spec §9、§2.3「首次关窗说明」一行
- 不许碰：授权的查询与申请
完成标准：
- [ ] 未授权时开关都显示为关；打开一个会申请，拒绝后按能否再弹显示「重试」或「打开系统设置」，有测试
- [ ] 关窗只问一次并记住；取消对话框时窗口不关，有测试
- [ ] `go test ./internal/view/...` 通过
- [ ] 安卓渠道在系统里被关掉时，对应开关显示「已在系统中关闭」，有测试
- [ ] 关窗的回答写进「关闭窗口时」，没有另存标记，有测试
