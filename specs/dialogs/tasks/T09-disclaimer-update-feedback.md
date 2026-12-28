# T09 免责声明、新版本、反馈
指派：sonnet　　依赖：T02
背景：第一次打开看到的就是免责声明。
范围：
- 要改：`internal/view/shell_disclaimer.go`、`internal/view/disclaimer/`（只动排版）
- 要改：`internal/view/shell_update_dialog.go`、`internal/view/feedback.go`
- 要改：spec §7、§9 末两行；`specs/update-notes-dialog/spec.md` 注明被取代的一句
- 要改：直接写 `Background(k.Track)` 的底色换成浮层令牌（深色弹窗里与底同色）：`feedback.go`
- 不许碰：免责声明的文字；`model.DisclaimerVersion`
- 参照：`internal/view/shell_disclaimer_test.go`
完成标准：
- [ ] 免责声明文字与改前一字不差，有测试
- [ ] 保存失败的提示在按钮上方，有测试
- [ ] `go test ./internal/view/...` 通过
- [ ] `TestDialogCloseWords`、`TestDialogMaxTwoButtons` 对这些文件通过
