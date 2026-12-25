# T03c 就地解锁与密钥丢失
指派：opus　　依赖：T02、T03b
背景：授权后不用退出重开；密钥真丢了要告诉用户重填哪几项。
范围：
- 要改：`internal/app/vaultlock.go` 改为运行中可解锁，`internal/i18n/*_vaultlock.go` 换掉「退出重开」的说法
- 要改：界面里用到密钥的入口：说明框、行内「重试」、要重新填写的清单
- 要改：spec §3.1 方案 4～7
- 不许碰：条目的数量和名字（T04）
- 参照：`internal/app/vaultlocked_test.go`、`internal/profile/locked.go`，安全修复的保护不得倒退；`profile.Store.SetVault` 可在运行中再调用
完成标准：
- [ ] `TestUnlockWhileRunning` 通过，期间新填的值不被覆盖，加 `-race` 也通过
- [ ] `TestKeyMissingAsks` 通过
- [ ] 本卡的授权项已加进 `TestCancelChangesNothing` 并通过
- [ ] 测试只用假钥匙串
