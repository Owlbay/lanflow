# T02 分组的行
指派：opus　　依赖：T01
背景：输入、选择、开关、动作四种行，三端同一套，替换各写各的字段。
范围：
- 要改：`internal/view/env/` 新增弹窗里的行和分组块；`controls_field.go` 需要的调整
- 要改：spec §3.5；桌面标签列随最长标签变宽
- 不许碰：各弹窗的内容
- 参照：设置页的行 `internal/view/settings/`
完成标准：
- [ ] 出错、置灰、大字号、长译文各有测试
- [ ] 手机点击范围不小于 44，有断言
- [ ] `go test ./internal/view/env` 通过
