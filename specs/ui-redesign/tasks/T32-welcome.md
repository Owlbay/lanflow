# T32 首次使用的欢迎页
指派：opus　　依赖：T10、T13、T30、T31

背景：T09、T10 留下的部分。没有订阅时，概览整页换成一屏引导（spec §9.2「首次使用」、决策 17）。

要做到：
- 三端都做：桌面、平板、手机，参考图 `Welcome`、`PadWelcome`、`PhoneWelcome`。参考图里导入成功后的「已导入 X」「开始连接」不做：导入成功后自动启动内核，直接显示概览，启动中、失败、手机的 VPN 授权都由概览的连接状态说明。
- 主按钮「从剪贴板导入」：点了才读剪贴板；没有链接就转到「输入链接…」并就地说明。「输入链接…」用现有的导入对话框，「选择文件…」用现有的文件选择。
- 用 T13 导出的 `subs.ImportLink`、`ImportFile`、`CheckLink`、`PickFile`，不在界面线程调用。下载中按钮显示阶段；失败写原因，留在这一屏；重复点不会导入两次。
- 首次导入只启动一次内核（以前桌面会启动两次，查清原因一起修）。
- 缺内核时：先导入，概览照常显示缺内核和下载入口。
- 用户在导入途中切到别的页，回来状态正确。

范围：
- 改：新建 `internal/view/overview/welcome.go`、`welcome_test.go`；`internal/view/overview/page.go`、`phone.go`（只换空状态那一处）；修两次启动所需的最小改动；`internal/view/snapshot_overview_test.go`、`phone_snapshot_overview_test.go`；`internal/i18n/en_view_overview.go`、`en_view_phone.go`
- 不许碰：`subs` 的导入对话框布局
- 不改 `copy.md`，改掉的文字在报告里列原文和新写法，由主会话更新
- `internal/view` 目录下的新测试放新文件；不读图片的外壳测试用 T29 的 `newSketch`、`newPhoneSketch`、`newTabletSketch`

完成标准（另见 spec §12）：
- [ ] 新测试 `TestWelcome`：剪贴板有链接、没有链接、导入失败、导入成功后只启动一次并显示概览；桌面、平板、手机都跑
- [ ] 三端浅色深色快照对照参考图；360 宽、英文、文字 2 倍没有截断
