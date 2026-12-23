# T03 对话框、弹层、菜单、撤销与提示
指派：opus　　依赖：T02、T05

背景：所有浮层和「删除可撤销」的机制。页面卡只调用它们。

要做到：
- 实现 spec §5、§6、§7 的提示条部分。`env.Dialog`、`env.Modal` 的签名不变；手机上带表单的自动变成底部弹层。
- 菜单展开动画先做小样：`PopoverMenuButton` 的 Panel 用 `AttachedOrigin` 加缩放过渡。做不出来时改为淡入加 4 点位移，并在报告里写明。
- 提交时机要覆盖：退出（`shell` 的退出流程等提交完成，最多 3 秒）、窗口隐藏、`Shell.SetBackground(true)`。
- 同一个 `Key` 重复删除只算一次。
- `DialogArea`、`DialogFields`、`DialogError`、`DialogButton`、`DialogWidth`、`DialogMaxHeight` 的签名和行为保留（PR #158）：弹层避开键盘、按钮常在、新错误滚到可见处，弹层里的按钮、标题栏按钮和复选框不抢输入框焦点（`KeepFocus`）。
- `env/dialog.go` 注释示例里的 `e.Phone` 改为 `e.Touch`；平板提示条现在暂用桌面位置，改到底部居中（spec §7）。
- T02 留下的两处小修，允许改对应的文件：`env/controls_header.go` 的页头只在桌面可以拖动窗口（`DragWindow`）；`kit.go` 里 `Banner` 的 actions 容器和 `Row` 的 control 容器放两个按钮时，手机上第二个会伸出卡片，改成放不下就换行，并补测试。
- `Btn.Chevron` 只画箭头，菜单现在由调用方用 `el.Menu(…)` 挂上，换成自绘菜单。

范围：
- 改：`internal/view/env/dialog.go`、`internal/view/env/notify.go`；新建 `internal/view/env/menu.go`、`internal/view/env/sheet.go`、`internal/view/env/undo.go`；`internal/view/env/env.go` 里撤销需要的字段；`internal/view/shell_toast.go`、`internal/view/shell_dialogs.go`；`internal/view/notify_test.go`、`internal/view/shell_dialogs_test.go`、`internal/view/polish_test.go`；`docs/notifications.md`；`internal/i18n/en_view_env.go`
- 不许碰：各页面的删除逻辑（页面卡自己改）；`internal/app`
- 可参照：MyGo `ui/mobile/sheet.go`（跟手、弹簧）、`ui/popovermenu.go`；`internal/view/shell_toast.go` 现有的带按钮提示条

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/subs ./internal/view/settings -run "Keyboard|DialogError|LongDialogs" -count=1` 通过
- [ ] 新测试 `TestUndo`：撤销、到时提交、被挤掉提交、`FlushUndo`、提交失败后恢复、⌘Z 只撤销最近一个、焦点在输入框时 ⌘Z 不撤销
- [ ] 新测试 `TestSheetDrag`：下拉 95 关闭；下拉 40 慢放弹回；快甩关闭；内容滚动时不误关；有未保存修改时先询问
- [ ] 新测试 `TestMenuKeyboard`：↑↓、回车、Esc、焦点还原；靠近底部时向上展开
- [ ] 新测试 `TestTextScaleDialogs`：2 倍文字、键盘弹出时，弹层的确认按钮仍可见
