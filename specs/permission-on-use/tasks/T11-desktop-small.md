# T11 桌面其余各项
指派：sonnet　　依赖：T01、T02
背景：几处互不相干的小改动，按项分别提交。
范围：
- 要改：`main_elevation_windows.go`、`main.go`、`main_autostart.go`、`internal/view/settings/general.go`：去掉以管理员启动，连同开关、横幅和确认框；原来开着的平滑降级
- 要改：`internal/autostart/`、`internal/view/settings/general.go`：显示系统实际状态
- 要改：`internal/view/background.go`、`settings/hotkey.go`：Wayland 默认不注册
- 要改：`internal/app/icloud_darwin.go`、`internal/view/overview/page.go`：不开同步就不读 iCloud
- 要改：`internal/app/configsync.go`：文件夹读一次失败就停
- 要改：`mygo.json` 用途文案；Windows 防火墙说明
完成标准：
- [ ] 每一项各有测试，各自一个提交
- [ ] `go test ./internal/... .` 通过；Windows 交叉编译通过
