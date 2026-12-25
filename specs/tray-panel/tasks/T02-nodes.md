# T02 节点卡
指派：opus　　依赖：T01
背景：换节点是打开面板最常做的事。这张卡把胶囊条、常驻搜索框换成一行标题加 6 行列表。
范围：
- 要改：`internal/view/tray_panel_nodes.go`、`tray_panel_icons.go`、`tray_panel_test.go`、`env.NodeName`（24→17 逐级缩字号，放不下再省略中间）及其测试
- 不许碰：代理页 `proxies/`；`env.NodeName` 现有调用处的样子不变
- spec §2、§3 中节点卡、搜索、测速、选代理组、自动测速组、负载均衡组、直连模式；§4 的键盘和读屏
- 高度由布局算，不再手工估行数（现在的 `trayMaxVisibleRows`）
完成标准：
- [ ] `TestTrayPanelOpensAtCurrentNode`、`TestTrayPanelNodeOneClick`、`TestTrayPanelFits`、`TestTrayPanelKeyboard`、`TestTrayPanelContrast` 通过
- [ ] 固定、取消固定的现有用例行为不变
- [ ] `go test ./internal/view/...` 通过
