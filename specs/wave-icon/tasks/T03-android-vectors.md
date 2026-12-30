# T03 安卓通知和快捷开关图标
指派：sonnet　　依赖：无
背景：安卓通知的小图标和快捷开关（磁贴）图标与菜单栏图标同形，现在是燕子的填充路径，要换成三道波浪的描边路径。画法在 spec §4，路径数据在 spec §3。
范围：
- 改 `internal/platform/tunnel/android/kotlin/src/main/res/drawable/ic_notif_vpn.xml`、`ic_tile_vpn.xml`：按 spec §4，两个文件内容相同，注释里的 swallow 改成 waves
- 改 `internal/platform/tunnel/android/widget_test.go` 的 `TestNoticesUseMark`：检查图标是一条白色路径、没有底板（一个 `<path`，`strokeColor="#FFFFFFFF"`，没有 `fillColor`），注释和报错文字里的 swallow 一并改掉
- 不许碰：`res/drawable-nodpi/ic_lanflow_logo.png`（T01 生成）、Kotlin 代码、其他资源
- 可参照：两个文件现在的 `vector` / `group` 结构
完成标准：
- [ ] `CGO_ENABLED=0 go test -shuffle=on ./internal/platform/tunnel/android/` 通过
- [ ] 改过的 `TestNoticesUseMark` 先看它失败一次：给 `ic_notif_vpn.xml` 临时加一条带 `fillColor` 的底板路径，测试失败；去掉后通过
- [ ] `git grep -n -i swallow -- internal/platform/tunnel/android` 无输出
- [ ] 有安卓构建环境时用 `aapt2 compile` 编译这两个文件通过；没有就在报告里写明没验证
