# T10 根证书到期与移除
指派：opus　　依赖：T01、T02
背景：到期后在后台弹框删信任；拒绝了也可能显示已移除。
范围：
- 要改：`internal/app/capture.go`、`internal/capture/trust/`、`main_capture.go`
- 要改：`internal/view/capture/decrypt.go` 与抓包页横幅；Linux、iOS 改为导出证书加步骤
- 要改：spec §2.1 根证书与抓包私钥各行、§3.4
- 不许碰：解密本身的流程
完成标准：
- [ ] `TestCertExpiryKeepsTrustNotice` 通过
- [ ] 两条移除命令只成功一条时不报「已移除」，有测试
- [ ] `go test ./internal/app ./internal/capture/... ./internal/view/capture` 通过
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
