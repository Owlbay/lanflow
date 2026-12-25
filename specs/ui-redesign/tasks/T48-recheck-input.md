# T48 复查修补：输入、搜索和统计
指派：opus　　依赖：T43、T45、T47

背景：修补后的复查没有明显问题，剩下的小问题分成 T48、T49 两张卡，互不改同一批文件。

要做到：
1. 聚合编辑器：屏幕键盘开着时，第一次点「生成配置」「导入 Lanflow / 保存到 Lanflow」就生效，用 `env.SubmitButton`；「保存为模板」有同样问题也一起改。没上屏的拼音不丢。
2. 搜索框：拼音没上屏就离开时，输入法留下的窄空格（U+2006）不影响匹配，所有搜索框都受益。手机统计页在失去焦点且结果变少的那一次，搜索行不跳。
3. 设置搜索：搜 asn、geoip、geosite、mmdb 能找到「内核 › 外部资源」里对应的数据库行。
4. 设置 › 常规 › 缓存：切换语言后名称马上跟着变，不中英混排。
5. 统计：英文最小窗口的「域名」维度，搜索框留在同一行右侧；柱子说明和路由图提示里的请求数有千位分隔符；离开页面时列宽缓存一起释放。

范围：
- 改：`subs/aggregate_left.go`、`aggregate_right.go`、`aggregate_phone.go`、`env/` 的搜索框、`stats/`、`settings/search.go`、`settings/caches.go`、统计相关英文词条、对应测试
- 不许碰：T49 的文件（`kit.go`、`overview/`、`conns/`、`capture/`、`netpage/`、`subs/page.go`、`settings/page.go`、`en_aggregate*.go`、`en_view_conns.go`、`docs/`）

完成标准：
- [ ] 每条都有测试，改坏产品代码时会失败
- [ ] `go vet ./internal/... .`、`go tool mygo vet .`、`go test ./internal/view/... ./internal/i18n` 通过
