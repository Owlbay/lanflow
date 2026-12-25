# T03 选择列表与菜单
指派：opus　　依赖：T01
背景：节点、代理组多时要能搜。
范围：
- 要改：新建 `env.Pick`（桌面从那一行展开，手机推进下一层，单选和多选）
- 要改：`internal/view/env/menu.go`：分组、灰字段、尺寸；超过 8 项自动改用 `env.Pick`
- 要改：直接写 `Background(k.Track)` 的底色换成浮层令牌（深色弹窗里与底同色）：`internal/view/palette.go`
- 不许碰：各调用处
- 参照：MyGo 的 `ComboboxBase`、`PopoverBase`
完成标准：
- [ ] `TestPick` 通过；500 项时打字不卡，有基准测试
- [ ] 上下键、Enter、Esc、读屏名称都有测试
- [ ] `go test ./internal/view/env` 通过
