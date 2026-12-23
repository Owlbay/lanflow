# T16 抓包页
指派：opus　　依赖：T06、T07

背景：桌面换样式；手机现在还是桌面表格，要做成两行列表加推入的详情。

要做到：
- 页头换成 `env.HeaderTools`，不再用 `env.SearchFit`（T15、T16 都换完后由 T25 删掉它）。加测试：英文界面最小窗口下，搜索框不窄于 160 或已收成图标。
- 744 宽的平板快照里标了 `wide` 而跳过的场景（按钮放不下），做完后去掉标记，让它们也出图。

不能丢的功能：未启用时的说明；倒计时与延长；选择项编辑；HAR 两种导出；证书安装 / 导出 / 重建 / 移除 / 清理（保留确认）；各横幅；重放、编辑重放、复制为 cURL；正文搜索；证书固定标签；安卓不显示本页。

范围：
- 改：`internal/view/capture/*.go`；新建 `internal/view/capture/phone.go`、`internal/view/capture/design_test.go`；`internal/view/snapshot_capture_test.go`、`internal/view/phone_capture_test.go`；`internal/i18n/en_capture.go`
- 不许碰：`internal/capture`；证书处理逻辑
- 参考图：`Capture`、`PadCapture`、`PhoneCapture`；手机推入页参照 `internal/view/conns/phone.go`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/capture -count=1` 通过
- [ ] 新测试：手机点一行推入详情，返回后滚动位置不变；清空后撤销，记录还在
- [ ] 开启解密走中间态，失败时开关回到关并显示原因
