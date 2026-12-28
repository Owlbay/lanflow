# T08 设置里的弹窗
指派：opus　　依赖：T02、T03、T04
背景：数量最多；其中「同步文件夹中已有配置」误点会覆盖文件。
范围：
- 要改：`internal/view/settings/`：spec §8.1～§8.4 中 `settings/` 的各项；§9「同步文件夹中已有配置」
- 要改：直接写 `Background(k.Track)` 的底色换成浮层令牌（深色弹窗里与底同色）：`settings/runtime_config.go`
- 要改：`settings/configsync.go` 的 `syncBanner`、`phoneBanner` 改用 `env.Banner`
- 不许碰：同步、备份、数据包的逻辑；`general.go` 的「以管理员启动」（permission-on-use/T11 去掉）
完成标准：
- [ ] 没选之前「继续」置灰；选错能取消且文件不变，有测试
- [ ] `TestDialogCloseWords`、`TestDialogMaxTwoButtons` 对这些文件通过
- [ ] `go test ./internal/view/settings ./internal/view` 通过
