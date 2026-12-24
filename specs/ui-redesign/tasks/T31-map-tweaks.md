# T31 出口图：光点、虚线、手势
指派：opus　　依赖：T08、T10

背景：spec 决策 19、20、37。

要做到：
- 自动换节点很频繁的组（负载均衡、自动选择）：上一次光点开始后 60 秒内再换节点，不再跑光点，线照常更新。用户自己换节点、重新连接时总是跑。分不清是谁换的，就只按时间算，在报告里写明。
- 删掉从出口到目标国家的虚线（`exitmap.go` 约 487 行）和只为它服务的数据、缓存、点击判断、读屏描述。目标国家的信息如果只在这里出现过，在报告里写明丢了什么。
- 触屏上（手机、平板）在地图上竖着滑，滚动所在页面；横着滑转地球；一次手势开始后方向不再变。双指缩放、双击复位、点路由线不变。桌面鼠标拖动仍可任意方向转。

范围：
- 改：`internal/view/overview/exitmap*.go`、`globe*.go` 及它们的测试；`docs/exit-map.md` 里虚线和手势的说明；用到的词条
- 不许碰：`overview/page.go`、`phone.go`、`hero.go`、`tiles.go`；MyGo 源码（手势做不到时停下报告）
- 不改 `copy.md`，改掉的文字在报告里列原文和新写法，由主会话更新
- `internal/view` 目录下的新测试放新文件；不读图片的外壳测试用 T29 的 `newSketch`、`newPhoneSketch`、`newTabletSketch`

完成标准（另见 spec §12）：
- [ ] `globe_perf_test.go` 的预算不放宽，`TestFlowStopsAfterTwoPasses` 仍通过
- [ ] 新测试 `TestFlowOncePerMinute`、`TestMapSwipe`（手机概览里从地图上竖滑，页面滚动、地球不转；横滑相反）
- [ ] 快照对照 `Main`、`PhoneHome`，没有虚线
