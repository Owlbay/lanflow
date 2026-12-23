# T13 订阅与导入
指派：opus　　依赖：T06、T07

背景：删除当前订阅、撤销和导入弹层都在这里，是撤销机制的样板。

不能丢的功能：更新进度 n/N；链接 / 文件 / 新建聚合三种导入；桌面拖入 YAML；深链预填；剪贴板预填；表头排序；双击启用；行菜单全部项；User-Agent、通过代理下载等高级项；到期、过期、更新失败的提示；手机左滑和下拉刷新；导入首个订阅后内核没起来时的提示；⌘R。

要做到：
- 首次导入触发的启动被用户取消（T04 的 `CancelStart`）后，`startFirst` 不再调用 `StartCore`，也不提示启动失败。
- `subs/page.go`「需要重新输入链接」的提示在移动端写「本机的安全存储」，不写「凭据管理器」。
- 手机外壳已经画大标题（T07）：删掉本页的 `env.LargeTitle` 调用和 `PhoneLargeTitle` 方法。有主按钮的页实现 `env.PhonePrimary`，外壳把它画在胶囊右边。
- 手机列表加 `.TrackScroll(e.PhoneScroll(<页面>))`，最后一行之后留 `env.BarRoom(c)`，内容才不会被底栏挡住。
- 744 宽的平板快照里标了 `wide` 而跳过的场景（按钮放不下），做完后去掉标记，让它们也出图。
- 给 T09 的欢迎页导出首次导入要用的函数（导入一条链接或一个文件，返回订阅名和失败原因；导入后的启动沿用 `startFirst` 现有逻辑，结果能让调用方知道是否已启动、没启动的原因）。只整理现有逻辑，不改变导入后的行为。

范围：
- 改：`internal/view/subs/page.go`、`dialogs.go`、`phone.go` 及测试（不含 `aggregate*`；`keyboard_test.go` 归本卡，T14 可改其中聚合的三项）；`internal/view/importlink.go`；`internal/view/snapshot_subs_test.go`、`internal/view/phone_subs_test.go`、`internal/view/phone_snapshot_subs_test.go`；`internal/i18n/en_view_subs.go`、`en_view_phone_subs.go`
- 不许碰：`internal/view/subs/aggregate*.go`（T14）；`internal/app`
- 参考图：`Subs`、`PadSubs`、`PhoneSubs`、`Import`、`PhoneImport`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/subs ./internal/view -run "Sub|Import" -count=1` 通过
- [ ] 新测试 `TestUndoDeleteSubscription`（spec 验收标准）
- [ ] 新测试 `TestDeleteCurrentSubscription`：先切换再删；切换失败则不删；撤销后切回；唯一的订阅置灰
- [ ] 新测试 `TestImportThenCancelStart`：首次导入 → 启动中取消 → 没有再次启动，订阅仍在
- [ ] 新测试 `TestImportErrors`：空、`abc`、下载失败时弹层不关、原因在输入框下面
