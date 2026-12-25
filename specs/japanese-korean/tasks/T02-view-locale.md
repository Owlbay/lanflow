# T02 界面和生成逻辑按四种语言处理
指派：opus　　依赖：T01
背景：多处代码只区分中文和英文，加了语言后会落到错误的分支。
范围：`main.go`、`main_phone.go`（`SetLanguages`、引入 `locales/ja`）；`internal/view/settings/general.go`（菜单由 `i18n.Languages` 生成）；`internal/view/env/format.go`；`internal/view/stats/page.go`；`internal/view/probe/{draw,rows}.go`；`internal/profile/aggregate.go`（决策 3）。先用 `grep -rn 'i18n\.\(EN\|ZH\)'` 找全。不碰 `internal/i18n`。
完成标准：
- [ ] 日期、国家、列宽在四种语言下的测试通过，取值同 spec 表格
- [ ] 测试：日语界面新建聚合订阅，存下的 `Lang` 是 `en`；已有订阅的 `Lang` 不变
- [ ] `go test ./internal/view/... ./internal/profile` 通过
