# T46 终验修补：文档和提示里写错的位置
指派：sonnet　　依赖：T42

背景：2026-12-24 终验发现的问题，用户同意一起修。先对照代码确认，再改。

要做到：
1. `README.md` 平台支持表和 Android 安装说明：安卓能在「设置 › 常规 › 关于」检查、下载并安装更新。
2. `docs/phone-ui.md`「开关行」：iPhone 和安卓都只有开关本身可点。
3. 应用内提示指错位置，中英文都改：权限组件重新安装在「设置 › TUN」；aTrust 兼容在「设置 › TUN › aTrust 兼容」；备份在「设置 › 同步」。在 `internal/app/service.go`、`atrustcfg.go`、备份相关文件和 `internal/i18n` 里找全，同类的再搜一遍。
4. `docs/service-split.md` 和 `internal/model/model.go` 的注释：撤销 agent 授权在「设置 › Agent」。
5. `docs/features.md`「设置」：配置同步、WebDAV 备份属于「同步」；补上「Agent」分栏。
6. `docs/design.md` §5.1 路由线：当前出口用 `Main`，不是 `Accent`。
7. `docs/logs.md`：看调试日志还要在日志页 ⋯ 里勾选「显示调试日志」。
8. `docs/limitations.md`「还没有在真机上验证的」：在模拟器上走过的写成「只在模拟器上试过」，依据是 `specs/*/tasks` 里写明的模拟器核对。
9. `docs/architecture.md`「清理内核缓存」改成按钮现在的名字「清理缓存」；`docs/data-bundle.md`「来自其他设备」按界面实际显示改写。

范围：
- 改：上面点名的文档、`internal/app` 里的提示文字（只改文字）、`internal/model/model.go` 的注释、`internal/i18n` 对应词条、断言这些文字的测试
- 不许碰：`internal/view/`

完成标准：
- [ ] 每条都在报告里写明依据的代码位置
- [ ] `go vet ./internal/... .`、`go test ./internal/app/... ./internal/i18n ./internal/view/settings` 通过
