# T03a 钥匙串静默读取与原样保存
指派：opus　　依赖：T01、代理认证安全修复合入主分支
背景：升级后一启动就要密码是最常见的打扰。先让读取不弹框，读不到也不丢数据。
范围：
- 要改：`main_secrets.go`、`main_capture.go`、`internal/app/configsecrets.go`、`configseal.go`、`settings.go`
- 要改：新增 macOS 静默读取（spec §3.1 三条硬规则）和 Linux 密钥环是否锁定
- 要改：spec §3.1 方案 1、2
- 不许碰：条目的数量和名字（T04）；内核启动（T03b）
- 参照：`internal/app/vaultlocked_test.go`、`internal/profile/locked.go`，安全修复的保护不得倒退
完成标准：
- [ ] `TestKeychainNeverUpdatesUnreadable`、`TestKeychainDenied` 的保存部分通过
- [ ] 弹框读取没有返回时，后台访问立即得到待授权、不阻塞，有测试
- [ ] 密文和明文是两种类型，把密文当值用编译不过
- [ ] 测试只用假钥匙串
