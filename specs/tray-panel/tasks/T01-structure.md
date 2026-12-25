# T01 面板骨架、连接段与控制卡
指派：opus　　依赖：notifications/T01、permission-on-use/T02
背景：把三段结构搭起来，换掉磁贴；节点卡先沿用现有实现，保证每一步都能用。
范围：
- 要改：`internal/view/tray_panel.go`、`tray_panel_controls.go`、`background.go` 的 `setTUN`、`tray_panel_test.go`、`tray_panel_contrast_test.go`、对应的 i18n 文件（四种语言）
- 不许碰：`tray_panel_nodes.go` 的列表部分、`trayart/`、`overview/`
- 可参照：`overview/hero.go` 的连接卡与出错按钮；`env/tun.go` 的组件流程
- 新增离屏快照用例，能输出面板各状态，后两张卡接着用
- spec §2、§3、§4 中连接段、控制卡、底栏、⋯ 菜单、agent 请求条的部分；说明和等待、未允许的样子用 permission-on-use/T02 的部件；§5 的 Windows、Linux 差异也在这张卡
完成标准：
- [ ] `TestTrayPanelErrorActions`、`TestTrayPanelTUNHelper` 通过
- [ ] 启动取消、慢开关的现有用例只改控件名称，行为断言不变
- [ ] `go test ./internal/view/... ./internal/i18n` 通过
- [ ] Linux 上没有 TUN 开关，系统代理占满一行；Windows、Linux 的快捷键显示为 Ctrl+Q，有测试
