# T03 右键菜单与文档
指派：sonnet　　依赖：T02
背景：右键系统菜单与面板保持一致，文档跟上。
范围：
- 要改：`internal/view/tray.go`（spec §6 两处）、`tray_test.go`、`docs/design.md` 第 7 节与 8.2、`docs/limitations.md`、`docs/linux.md` 中提到面板的句子、`specs/ui-redesign/spec.md` 非目标里的那一句（注明被本 spec 取代）
- 不许碰：`tray_panel*.go`
完成标准：
- [ ] 启动中点「内核」会取消启动，有测试
- [ ] 没在解密时菜单里是「打开抓包…」，解密中才有「HTTPS 解密」，有测试
- [ ] `go test ./internal/view/...` 通过；文档与实现一致
