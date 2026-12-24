# T55 CI 上与字体无关的失败
指派：opus　　依赖：T54
背景：PR 的第一次 CI 里，一部分失败与字体无关：测试按 Mac 写死、有时间竞争，或静态检查不通过。产品在别的系统上真有问题的，修产品。
范围：下列测试和它们直接测的代码；`internal/view/env/envtest/design.go`；`.github/workflows/ci.yml`、`scripts/testparts`。不碰文字布局（T56、T57）。
- 没有「抓包」入口：`TestConnectStates/on_a_tablet`、`TestTabletSwitches`、`TestEnglishCaptureWhole`、`TestCapturePathsTell`。先查清 Linux、Windows 上为什么没有。
- `TestSearchAcrossTabs`、`TestCopyTerminalCommand`、`TestMenuKeyboard`、`TestClearCaptureThrough`。
- 导出，Windows：`TestCSVSaved`、`TestExport`、两个 `TestExportsSaved`、`TestMobileExports`、`TestReportSaved`、`TestSharedFilesDropped`；Linux 也有 `TestMobileExports`。
- 像素，Windows：`TestAccentLeavesNothingBehind`、`TestAccentLeavesNothingOver`、`TestFieldsLinesFocus`、`TestLookSwitchMatches`、`TestTraySelectedGroupOutline`。
- 竞态，macOS：`TestProbeListsInBackground`。
- 静态检查：`staticcheck` 报 `ast.Object` 已弃用（SA1019），改成不依赖它的写法，规则检查的能力不变。
- 某一份失败时，汇总任务 `Test (<系统>)` 会把那一份的上千个测试都列为没跑：查清原因，失败的份只写一行。
完成标准：
- [ ] 每个失败都写明原因；修的是产品还是测试，以及理由。断言不放宽。
- [ ] `go test ./internal/view/... ./internal/app/... ./scripts/...` 通过；`GOOS=linux`、`GOOS=windows` 的 `go vet ./...` 通过
- [ ] 「按系统变化」的行为在 Mac 上也能测到：测试里指定系统，不靠运行它的机器
