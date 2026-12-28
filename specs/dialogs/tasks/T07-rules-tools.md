# T07 规则、网络、抓包、统计、检测的弹窗
指派：sonnet　　依赖：T02、T03、T04
背景：按清单逐项换。
范围：
- 要改：`internal/view/rules/`（含 `ruleform/`）、`netpage/`、`capture/replay.go`、`capture/editor.go`、`stats/`、`probe/settings.go`、`probe/page.go`、`conns/`、`logs/` 里 spec §8.2、§8.4 的各项
- 要改：直接写 `Background(k.Track)` 的底色换成浮层令牌（深色弹窗里与底同色）：`rules/testdialog.go`
- 参照：T05、T06 的写法
完成标准：
- [ ] 「走向」和应用选择能搜索，有测试
- [ ] `go test ./internal/view/...` 通过
- [ ] `TestDialogCloseWords`、`TestDialogMaxTwoButtons` 对这些文件通过
