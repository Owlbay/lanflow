# T02 设置页默认勾选与文档
指派：sonnet　　依赖：无
背景：spec §设计 1（界面默认值）、§4。让「包含链接订阅的已下载内容」默认勾选，并把新设备的流程写进文档。
范围：
- 要改：`internal/view/settings/databundle.go`、`internal/view/settings/databundle_phone.go`（默认值为 true；如果 `dataBundleUI` 是零值初始化，就在创建 Page 或打开同步页时设好默认值），以及相应的 `*_test.go`；`docs/data-bundle.md`、`docs/config-sync.md`
- 如果改了面向用户的文字，同步修改 `internal/i18n` 里的英文
- 不许碰：`internal/app/**`、`internal/profile/**`
- 可参照：`databundle_test.go`、`databundle_phone_test.go` 中现有的勾选测试
完成标准：
- [ ] `go test ./internal/view/settings -run DataBundle` 通过，包含新测试：桌面和手机上的勾选框默认都是勾上的
- [ ] `go test ./internal/i18n ./internal/view` 通过
