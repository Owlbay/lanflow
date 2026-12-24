# T49 复查修补：对齐、英文和文档
指派：opus　　依赖：T43、T44、T47

背景：同 T48。

要做到：
1. 桌面抓包列表：主机和路径被截断时，悬停能看到完整地址（路径用打码后的），与 docs/capture.md 的说法一致。列宽不变。
2. 英文不留半个词：平板竖屏订阅表里聚合订阅的类型写 Aggregate（中文不变）；平板连接详情的两个「始终走…」按钮缩短到放得下。
3. 新建聚合订阅的英文主按钮由 Import 改为 Save：现在像是「读入来源」。
4. 平板概览的首块和其他页一样高（桌面若同样错开也一致）；平板 1180 宽的设置卡片右边缘与页头对齐。
5. 手机设置行：没有说明文字、没有放大文字时，标签和值放得下就在同一行。
6. 手机概览「代理 / 直连」两行的上传、下载数字各自对齐。
7. 手机网络 › DNS 英文 360 宽：「Change」换行后与上一行左边对齐。
8. 快照 `dialog-hosts` 真正打开 hosts 对话框，打不开就失败。
9. 文字：`docs/notifications.md` 的提示条边距补上横屏；`copy.md` 里反馈上报的位置改为「设置 › 常规 › 关于 › 反馈上报」；删掉 `kit.go` 里没有对应函数的 Dot 注释。

范围：
- 改：`capture/list.go`、`subs/page.go`、`overview/`、`settings/page.go`、`kit.go`、`netpage/dns.go`、`conns/detail.go`、`snapshot_settings_test.go`、相关英文词条、上面点名的文档、对应测试
- 不许碰：T48 的文件（`stats/`、`env/`、`subs/aggregate_*.go`、`settings/search.go`、`settings/caches.go`）

完成标准：
- [ ] 每条都有测试或快照证明；第 5 条看过全部手机设置画面，标签没有被挤成一字一行
- [ ] `go vet ./internal/... .`、`go tool mygo vet .`、`go test ./internal/view/... ./internal/i18n` 通过
