# A01 颜色分组、新取值和当前主题
指派：opus　　依赖：无（`ui-redesign` 的 T25、T38 提交后）

背景：后面所有卡都从这里取颜色。

要做到：
- 按 spec §1 拆出 `accents`，`TokenSet` 由强调色、底色、固定色拼成；当前主题是原子指针，`Tokens` 和 `tokensOf` 都从它取。`ApplyTheme` 的签名不变。
- 按 §2 改取值、加新令牌；`OnFill` 拆开，全部使用处改掉；`switch.go` 不再引用 `lightTokens`。
- 主路由、下载曲线、用量条、占比条、统计柱改用 `Main`；`REJECT` 用 `Reject`；`routeHues` 改成按外观区分并进 `TokenSet`。聚合来源图、订阅用量也算。
- 主按钮、危险按钮、NEW 标记的悬停统一用 `FillHover`。「正在连接」的圆点按 §1。
- `contrast()` 按 §2 末段补齐颜色部分；描边由 A04、A05 用。
- `themeFor` 明确写 `Focus`、`AccentText`、`InverseText`、占位色，不靠 `WithAccent` 推。
- 规则页的颜色缓存键改为令牌指针。
- 同步 `DESIGN.md` §2 和 `specs/ui-redesign/spec.md` §3.1 的取值表。

范围：
- 改：`internal/view/env/`；`overview`、`stats`、`subs`、`conns`、`rules`、`proxies` 里只为换令牌；`shell_toast.go`、`shell_update_dialog.go`；对应测试；`DESIGN.md`、`specs/ui-redesign/spec.md` §3.1
- 不许碰：布局、`internal/app`

完成标准：
- [ ] `TestTokenContrast` 改成对 `accents` × 浅深 × 普通和增强对比度循环，含悬停、焦点环、搜索命中、占位文字
- [ ] 新测试 `TestRouteColorsApart`：两两比较，含色弱模拟
- [ ] 新测试 `TestAccentLeavesNothingBehind`：换成绿色、橙色强调色后，桌面和手机各页没有旧强调色（代码高亮、代理组图标、国旗除外）；运行中切换也一样
- [ ] `go vet ./internal/...`、`go test ./internal/view/... ./internal/i18n` 通过
