# T12 启用日语和韩语，查漏翻和截断
指派：opus　　依赖：T01–T10
背景：译文齐全后对用户开放，并在真实界面上检查。
范围：`internal/i18n/i18n.go`（`pending` 移进 `Languages`）；`internal/view/i18n_test.go`、`english_fit_test.go`（按语言执行）；译文里发现的错译、截断和术语不一致；`docs/design.md` 的语言一行、`docs/development.md` 的 `internal/i18n` 一行。
完成标准：
- [ ] spec 的全部验收标准，逐条附证据；iOS 模拟器截图包括概览、代理、设置和导入错误，日韩各一组
- [ ] 抽查 100 条译文与中文对照，错译修完
