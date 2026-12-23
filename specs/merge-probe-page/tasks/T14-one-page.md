# T14 检测页合成一页（桌面与手机）
指派：opus　　依赖：T10
背景：spec §1、§12。用户直接看到的部分；布局参照 `preview.html`，行以 spec 为准。
范围：
- 要改：`internal/view/probe/**`（按「页面与行部件 / 本机泄漏 / 出口 IP / 服务解锁 / 手机 / 报告」分文件，不再堆在 `page.go`）、`internal/i18n/en_view_probe.go`、`internal/view/` 下快照、手机、i18n、命令面板测试中的检测部分、`palette.go` 的「运行泄漏检查」、`UIState.ProbeTab`（删除）
- 本卡画三组的全部行；网段名单行、更多服务、稳定性与历史的操作按钮和检测设置由 T15 接上。名单行按 `ListsChecked` 与 `Lists` 显示，都为空时写「未启用」
- 报告合并为一份并默认打码，完整版要确认
- 手机：离开检测页时收起推入的出口列表（`Hidden()`，注意 spec 写的线程要求）
- 不许碰：`internal/app/**`（T11–T13 正在改）、其他页面、`DESIGN.md`、`CHANGELOG.md`
- 可参照：现有 `leakRow` 的折叠行与 `leak.go` 只滚列表的写法；`netpage.Page.PhoneActions`；`env.NavRow`、`env.ActionRow`
完成标准：
- [ ] `go test ./internal/view/... ./internal/i18n` 通过，包含 `TestProbePageAllRows`（本卡先断言三组）、`TestProbePageOneRun`、`TestProbePageFits`、`TestReportRedaction`、`TestPhoneTouchTargets`、`TestDesignScales`
- [ ] 有测试断言：`ip:<节点>` 打开后选中节点并只调用一次 `ProbeAll`；两个地址时评分写在各自的地址下；手机上推入出口列表后切到「首页」再回来，看到的是检测页
- [ ] `GOOS=windows`、`GOOS=linux`、`GOOS=android GOARCH=arm64` 的 `go vet ./internal/view/...` 通过
- [ ] 看过五种状态在浅色 / 深色、默认 / 最小窗口、手机两种外观下的快照
