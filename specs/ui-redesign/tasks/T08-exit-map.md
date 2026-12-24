# T08 出口图
指派：opus　　依赖：T05。用户已同意下载 `ne_110m_land.geojson`（见 spec「开放问题」3），不得下载其他文件

背景：设计稿唯一的主视觉。用户明确说过粗弧线、光晕和标签框很丑。

要做到：
- 按 spec §9.3。轮廓在地平线处要正确裁切，不出现横穿画面的直线。
- 轮廓数据简化到编入程序后增加不超过 60 KB。
- 路由颜色用 `env.RouteColorsFor`，和统计、连接一致。

不能丢的功能：拖动旋转、滚轮和双指缩放、放大缩小按钮、双击复位；点路由线跳到连接页并筛选；实测 / 推测标注；名不副实提示；同城多路由；全局和直连模式；读屏用的地图描述；窗口隐藏时释放缓存。

范围：
- 改：`internal/view/overview/globe.go`、`globe_draw.go`、`globe_ground.go`、`exitmap.go`、`exitmap_routes.go`、`exitmap_hit.go`、`exitmap_list.go` 及它们的测试；`tools/landgrid/main.go`（加轮廓输出）；新建 `internal/geo/land_outline_data.go`（生成）；`internal/geo/land.go`；`THIRD-PARTY-NOTICES.md` 地图数据一节；`docs/exit-map.md` §4；`docs/design.md` §5.1「出口地图规则」
- 不许碰：`internal/view/overview/page.go`（T09）、`internal/view/overview/phone.go`（T10）、出口识别与实测逻辑
- 参考图：`Main`、`MainDark`、`PadHomePortrait`、`PhoneHome`

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] `go test ./internal/view/overview ./internal/geo -run "Globe|Exit|Map|Land" -count=1` 通过，`globe_perf_test.go` 的预算不放宽
- [ ] 新测试 `TestFlowStopsAfterTwoPasses`：连上 4.8 秒后不再请求动画帧；换节点后再跑两遍
- [ ] 新测试：减少动态效果时没有光点，线直接是最终样子
- [ ] 快照：上海到东京和香港、上海到洛杉矶（跨太平洋）、只有直连、断开、位置未知，浅色深色各一张
