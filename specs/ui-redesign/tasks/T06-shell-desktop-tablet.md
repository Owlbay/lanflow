# T06 桌面与平板外壳
指派：opus　　依赖：T02、T03、T05

背景：侧栏、平板图标栏、⌘K 面板、快捷键，以及快照测试的拆分，给页面卡铺路。

要做到：
- 按 spec §9.1、§10。侧栏宽 212，去掉右侧分隔线。侧栏宽度只在一处定义，`env/pane.go`、`capture/page.go` 引用它。
- 拆分快照时，`showProbe`、`showStale`、`openLines`、`probeThenStop`、`missingNode`、`allChecks`、`setChecks` 移到 `snapshot_probe_test.go`，`snapLang` 留在 `snapshot_test.go`，名称和签名不变（手机测试也在用）。`TestTabletSnapshots` 同样接上 `probe_more_test.go` 的 `moreSnapshots`。
- `env/connstate.go`：由 `model.Status` 和形态得出 spec §8.1 五种状态的纯函数，侧栏底部先用，T09、T10、T24 共用。切换内核版本期间的启动不能取消（走 `internal/app/cores_switch.go`），那时不显示「再点一次可取消」；从现有状态判断不出来就停下这一点并报告。
- ⌘K 结果里设置项只写所在分栏，如「外观　常规」；页面不加附注。
- 侧栏选中行的连接数用 `Text`：`Muted` 放在浅色 `Selected` 上不到 4.5:1。
- `Shell.nav == env.NavRail` 时画图标栏；保留 `tabletBack`（系统返回键）和 `captureShown`。
- 移动端的 ⌘K 是「全部分组和操作」的例外：`Mobile` 时去掉开关系统代理、开关 TUN、复制终端代理命令，安卓再去掉开关抓包；设置结果去掉移动端没有的条目（`internal/view/settings/search.go`：TUN、Agent 分栏，开机启动、全局快捷键、内核版本等，允许改这个文件）。`TestTabletHidesDesktopOnly` 要打开搜索面板检查一次。

不能丢的功能：「NEW」标记；抓包项的显示条件和「解密中」徽标；连接数徽标；状态条点击回概览；窗口拖动；拖放导入；⌘K 的全部分组和操作；⌘1–⌘9、⌘,、⌘F、⌘R；macOS 侧栏毛玻璃改为纯色 Bg（设计如此）。

范围：
- 改：新建 `internal/view/env/connstate.go`；`internal/view/shell.go`、`internal/view/shell_sidebar.go`、`internal/view/shell_update.go`、`internal/view/palette.go`、`internal/view/shortcuts.go`、`internal/view/keys.go`、`internal/view/host.go`；`internal/view/capture/page.go` 里写死的 800 列宽来源（只改这一处）；`internal/view/shell_test.go`、`internal/view/palette_test.go`、`internal/view/shortcuts_test.go`、`internal/view/tablet_test.go`；把 `internal/view/snapshot_test.go` 的场景按页拆到 `internal/view/snapshot_<页>_test.go`；`internal/i18n/en_view_shell.go`、`en_view_search.go`
- 不许碰：`internal/view/shell_phone.go`（T07）、`internal/view/shell_toast.go`（T03）
- 参考图：`Main`、`PadHome`、`PadHomePortrait`、`PadProxiesPortrait`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view -run "TestShell|TestPalette|TestShortcuts|TestTablet"` 通过
- [ ] 新增 `TestTabletSnapshots`：1180×820、820×1180、744×1133，浅色深色
- [ ] 最小窗口 1000×680 和 Windows 的 1000×600 下，侧栏所有项和底部状态可见
