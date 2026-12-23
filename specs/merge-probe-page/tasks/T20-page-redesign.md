# T20 检测页新版式
指派：opus　　依赖：无（状态常量已在 `internal/model/probe.go`）
背景：用户看过单列长表的真实效果后说「太丑了」，要求全面优化。改成结论卡 + 两栏卡片 + 服务格。
依据：`spec.md` §1（全文）、`preview.html`（在浏览器里打开看四种状态）、`DESIGN.md`、`docs/phone-ui.md`。概览、统计页是同一家族的参照。
范围：
- 可改：`internal/view/probe/**`、`internal/view/kit.go` 与 `internal/view/env`（只为新增状态标记组件等复用件）、`internal/view/` 下与检测页有关的测试和快照用例、`internal/view/env/envtest`、`internal/i18n/en_view_probe*.go`（或检测页英文条目所在文件）、`internal/app/fake/probe*.go`（只为补快照所需的示例状态）、`docs/design.md` §5.9 与 §4 中关于检测页滚动的说法、`docs/phone-ui.md` 的检测页段落、`DESIGN.md`（只补新增的状态标记和两行行高 52）。
- 不许碰：`internal/app` 的非 fake 代码、`internal/model`、`specs/`、默认值。
要点：
- `rows.go` 的 group / row 数据仍是桌面、手机、报告共用的唯一来源；报告内容和打码不得变化（「报告」入口改成菜单除外）。
- 结论卡的内容也从同一份 state 得出，做成可单测的纯函数。它不得得出 §1 不允许的结论（没有地址、内核停止、节点不存在、全部失败、检测中、多地址、直连都要覆盖）。
- 保留现有行为：`passFocus` 的键盘焦点、`kept`、`Hidden()` 无竞争、↻、启用、修复入口、无障碍名称（服务格的名称要含结论和原因）、节点消失的提示。
完成标准：
- [ ] `go test ./internal/view/... ./internal/i18n` 通过，`TestDesignScales`、`TestPhoneTouchTargets` 在内
- [ ] `go vet ./internal/view/...` 与 `go tool mygo vet .` 通过
- [ ] 新增或改写测试：`TestProbePageFits`（1180 × 780 下结论卡、两栏与服务解锁最后一行可见；1000 × 680 下无横向溢出）、`TestVerdict*`（结论卡各状态）、不可用 / 部分 / 需要验证 / 限流 / 无法判断的原因不悬停可见
- [ ] 渲染快照并亲自看图：`LANFLOW_SNAP_DIR=<新建目录> LANFLOW_SNAP_ONLY=probe go test -run 'Snapshots$' ./internal/view`，桌面默认 / 最小窗口、浅色 / 深色、中英文、手机 iPhone / Android，各状态没有截断、重叠或大片空白
