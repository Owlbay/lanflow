# T56 Linux 和 Windows 字体下的页面布局
指派：opus　　依赖：T54
背景：Linux 用 Pango（宽度和行高取整，中文字体行高更大），Windows 用 Segoe UI 和雅黑。PR 的第一次 CI 里，下列测试因此失败。
范围：`internal/view/` 下的 `probe`、`stats`、`overview`、`conns`、`rules`、`settings`、`netpage`、`subs`，以及根目录里的 `phone_stats*_test.go`、`phone_net*_test.go`。不碰 `internal/view/env` 的共用控件和外壳（T57）；确实要改的写进报告。
- `probe`：`TestColumns`、`TestAddressOneLine`、`TestLargeText`、`TestVerdictWholeTouch`
- 统计：`TestPhoneStatsReadingInTitle`、`TestPhoneStatsReadingTwoLines`
- `TestNothingCutOff`、`TestColumnsFitNarrowPage`、`TestExitGroupsWhole`、`TestSearchFits`
- 网络：`TestPhoneChainWhole`、`TestPhoneSitesRoom`、`TestPhoneResultsStay`、`TestPhoneDNSLinkStartsLine`
- `TestNarrowFactsWhole`
完成标准：
- [ ] 文字真的被截断、重叠或跳动的，修布局；Mac 上的画面不变，除非原来就不对
- [ ] 测试写死了 Mac 数值的，改成按当时字体量出来的关系；浮点误差只允许 0.01 像素。不删、不跳过、不放宽，逐条写理由
- [ ] 上面的测试在正常字体、模拟的 Linux 和 Windows 字体下都通过；`go test ./internal/view/...` 通过
