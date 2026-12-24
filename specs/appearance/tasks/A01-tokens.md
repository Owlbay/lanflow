# A01 颜色分组、新取值和当前主题
指派：opus　　依赖：无（`ui-redesign` 的 T25、T38 提交后）

背景：后面所有卡都从这里取颜色。

要做到：
- 按 spec §1 拆出 `accents`，`TokenSet` 由强调色、底色、固定色拼成；当前主题是原子指针，`Tokens` 和 `tokensOf` 都从它取。`ApplyTheme` 的签名不变。另有一个入口能按指定的「主题颜色 + 深浅」画一帧：切换动画要用旧主题多画一帧，不能只能读当前的。
- 按 §2 改取值、加新令牌；`OnFill` 拆开，全部使用处改掉；`switch.go` 不再引用 `lightTokens`。
- 主路由、下载曲线、用量条、占比条、统计柱改用 `Main`；`REJECT` 用 `Reject`；`routeHues` 改成按外观区分并进 `TokenSet`。聚合来源图、订阅用量也算。
- 主按钮、危险按钮、NEW 标记的悬停统一用 `FillHover`。「正在连接」的圆点按 §1：`ConnState.Kind()` 返回新的一种，由 `env.ToneOf` 给 `Nav`，调用处不用改。
- `contrast()` 按 §2 末段补齐颜色部分；描边由 A04、A05 用。
- `themeFor` 明确写 `Focus`、`AccentText`、`InverseText`，不靠 `WithAccent` 推。MyGo 的主题没有占位色字段：在 `env.Input`、`env.SearchBox`、页头搜索里用 `PlaceholderColor` 设，`TextMuted` 不动。
- 导出 `env.TokensFor(dark, contrast)`，走同一个当前主题，给没有 `ui.Context` 的托盘用。
- 规则页的颜色缓存键改为令牌指针。
- 同步 `DESIGN.md` §2 和 `specs/ui-redesign/spec.md` §3.1 的取值表。

范围：
- 改：`internal/view/env/`；`overview`、`stats`、`subs`、`conns`、`rules`、`proxies` 里只为换令牌；`shell_toast.go`、`shell_update_dialog.go`、`shell_phone.go`、`settings/phone_android_ui.go` 里只为换令牌；对应测试；`DESIGN.md`、`specs/ui-redesign/spec.md` §3.1 和 §8.1 的「强调色，呼吸」
- 不许碰：布局、`internal/app`

完成标准：
- [ ] `TestTokenContrast` 改成对 `accents` × 浅深 × 普通和增强对比度循环，含悬停、焦点环、搜索命中、占位文字，口径按 spec §6。例外名单按深浅分开，深色加「Muted 在选中且悬停的行上」（4.29，产品里不用），`DESIGN.md` 的例外表同步；占位文字只比 Card 和 Track
- [ ] 新测试 `TestRouteColorsApart`：两两比较，含色弱模拟
- [ ] 新测试 `TestAccentLeavesNothingBehind`：按 spec §6 换两种怪颜色，桌面和手机各页没有前一种（代码高亮、代理组图标、国旗除外）
- [ ] `go vet ./internal/...`、`go test ./internal/view/... ./internal/i18n` 通过
