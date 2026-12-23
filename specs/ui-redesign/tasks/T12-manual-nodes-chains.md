# T12 手动节点与链式代理对话框
指派：sonnet　　依赖：T03

背景：设计稿没画，字段和校验不变，只换控件。

不能丢的功能：全部协议字段与校验；从链接解析；链路的启用、编辑、测试延迟、上移下移、删除、UDP 与 WireGuard 提示。删除改为撤销。

范围：
- 改：`internal/view/proxies/manual_dialog.go`、`chains.go` 及测试
- 不许碰：`internal/view/proxies` 其余文件（T11）；`internal/app`
- 参照：`refs/Import.webp`、`refs/PhoneImport.webp` 的表单样子；T03 的弹层

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/proxies -run "Manual|Chain" -count=1` 通过
- [ ] 10 种协议的表单在 390 宽、键盘弹出时都能滚到最后一项并看到确认按钮
