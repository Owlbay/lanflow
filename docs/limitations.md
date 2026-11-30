# 已知限制

- Windows 版的测试（含内核端到端测试和界面测试）在 CI 的 Windows 机器上运行，尚未在真实 Windows 桌面上人工验证。
- TUN 已在 macOS 26 虚拟机中实测（`scripts/vm-tun-test.sh <虚拟机名>`）：安装权限组件、开启 TUN、无代理设置的请求被 TUN 接管、关闭后路由恢复、卸载无残留。图形界面里的管理员授权弹窗尚未实测。
- 「自动设置系统 DNS」目前只支持 macOS；Windows 上 DNS 若指向局域网地址，查询不经过 TUN，只能按 IP 和嗅探分流。
- aTrust 兼容尚未在装有 aTrust 的机器上实测。
- 本机同时运行其他代理软件的 TUN 时，「直连」探测也会被其接管，地图上「你」的位置可能不准。
- HTTPS 解密在 Windows 上只做了编译检查，CNG 密钥与 `CurrentUser\Root` 的证书信任尚未实测；卸载程序不会移除根证书，需要先在应用内移除。详见 [capture.md §15](capture.md#15-实现状态)。
- macOS 14 起，未授予定位权限时系统隐藏 Wi-Fi 名称。
