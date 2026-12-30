# 日志与诊断

- **Lanflow 运行日志** `lanflow.log`（macOS `~/Library/Logs/Lanflow/`，Linux `$XDG_STATE_HOME/Lanflow/logs/` 默认 `~/.local/state/Lanflow/logs/`，Windows `%LOCALAPPDATA%\Lanflow\Logs\`，满 5 MB 轮转，保留 1 份）：记录内核启停、重载和崩溃，系统代理、TUN 和模式切换，权限组件安装，订阅导入、更新和自动更新，覆写保存，设置改动（只记字段名），系统 DNS 的设置与恢复，aTrust 检测结果，以及界面上弹出过的每条提示和错误。写入前会把链接改成只保留域名，并给 token、password 等值打码。
- **内核日志** `mihomo.log`（同目录，5 MB 轮转）；TUN 模式下由权限组件运行的内核写 `<数据目录>/core/mihomo-tun.log`；权限组件的日志在 macOS `/Library/Logs/Lanflow Helper/`、Linux `/var/log/lanflow-helper/helper.log`、Windows `%ProgramData%\Lanflow Helper\Logs\`。
- **日志页**：可在「内核」和「Lanflow」两种日志之间切换，支持级别筛选、搜索、暂停、复制，也可在访达中显示对应文件。要看 DNS 解析过程，把内核日志级别调到「调试」，在日志页 ⋯ 里勾选「显示调试日志」，再搜索 `dns`。
- **导出诊断信息**（日志页 ⋯ 菜单，或「设置 › 常规」）：打包成 ZIP，包含上述日志（每个文件最多取最后 2 MB）、运行时配置和覆写（只保留节点名称和类型，删去服务器地址、UUID、密码、密钥和传输参数）、设置、状态摘要、订阅列表（只保留域名），以及系统路由表、DNS 解析器和系统代理设置。内核日志里仍有访问过的域名，分享前请自行检查。
