# T13 Developer ID 签名与公证
状态：取消（用户 2026-12-27：暂不考虑证书，见 spec 决策 1）
指派：opus　　依赖：用户先买 Apple Developer Program 并创建证书
背景：固定签名后，升级不再问钥匙串。
范围：
- 要改：`.github/workflows/release.yml`、`mygo.json` 的签名设置、`docs/verify-download.md`
- 要改：证书和密码只放 GitHub Secrets，由用户自己填；仓库、日志、草稿里都不出现
- 不许碰：其他平台的发布步骤
- 参照：现有 ad-hoc 签名步骤；没有配置证书时仍能照旧发布
完成标准：
- [ ] `codesign --verify --deep --strict` 与 `spctl --assess` 在 CI 里通过
- [ ] 权限组件和内核在新签名下仍能装、能校验
- [ ] 虚拟机里先后装两个新签名的构建，第二次升级不问钥匙串
- [ ] 签名后的版本里，点「添加规则…」能弹出定位授权并读到 Wi-Fi 名（T09 完成后）
