# T37 收尾：其余文档的旧说法、没人用的陆地位图
指派：opus　　依赖：T36、T31

背景：T36 的范围外还有几份文档写着重做前的行为；出口图改用 Natural Earth 轮廓后，`internal/geo` 的海陆位图只剩测试在用。

要做到：
- `docs/phone-android.md`：第 124 行一带写首次添加订阅不会自动启动内核，按现在的代码改（安卓由界面启动，见 `internal/view/subs/page.go` 的 `startFirst`）；同文件其他和现在界面不符的地方一起改。已写明日期的实测记录不改写，只在需要时注明之后的变化。
- `docs/design.md`：§1 的「导航」「概览主视觉」两行、§3.4 的托盘图标状态（§7 是四种）、§12 的「地图上的目标国家」和「明确不做」里的 JS 脚本覆写（先在代码里确认已实现）。
- `docs/aggregate.md`：补上保存聚合订阅时离开页面才弹结果，留在页内不弹；同文件里取消编辑的行为按代码核对。
- `docs/advanced.md` §6：侧栏结构换成现在的；这一节是当时的建议，改成写现在放在哪里，或指向 `docs/design.md`，选短的。
- 删掉 `geo.OnLand`、`onLand`、位图数据和它的生成程序、测试。先确认产品代码、脚本、`go:generate` 都没有用到；有用到就停下报告。`docs/development.md`、许可说明里相关的字句一并改。

范围：
- 改：上面点名的文件；`docs/phone-ui.md`、`docs/exit-map.md`、`THIRD-PARTY-NOTICES.md` 里相关的字句；`internal/geo/`、`tools/landgrid/main.go`、`internal/view/overview/globe_ground_test.go` 只为删位图（生成出的陆地轮廓须逐字节不变）
- 不许碰：`internal/view/` 的其他文件、`internal/i18n/`、`main.go`（T25 正在改）；陆地轮廓数据；`specs/`（报告除外）

完成标准：
- [ ] `grep -rniE 'OnLand|landBits' --include='*.go' .` 没有旧位图的结果
- [ ] `go vet ./...`、`go test ./internal/geo/... ./internal/view/overview` 通过
- [ ] 每处文档改动写明依据的代码位置
- [ ] 报告里按两条提交列文件：文档一条，删位图一条
