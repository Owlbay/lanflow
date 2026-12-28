# T03b 待授权时怎样启动
指派：opus　　依赖：T03a
背景：读不到密钥时，能照上次的配置跑就跑，不能就说清原因。
范围：
- 要改：`internal/app/service.go`、`lifecycle.go`：启动顺序、`runtime.yaml` 输入指纹
- 要改：`internal/view/overview/hero.go` 和 `internal/view/tray_panel.go` 的「启动需要读取节点密码」与「继续」
- 要改：spec §3.1 方案 3
- 不许碰：解锁流程（T03c）
- 参照：`internal/app/vaultlocked_test.go`、`internal/profile/locked.go`，安全修复的保护不得倒退
完成标准：
- [ ] `TestKeychainDenied` 的启动部分通过：启动不超过 20 秒；配置没变沿用上次，有变不启动
- [ ] 测试只用假钥匙串
