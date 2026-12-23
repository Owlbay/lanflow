# T01 手机公共部件：可滑动的分段控件
指派：sonnet　　依赖：无
背景：spec §设计 1。T02、T04 都用它，先做。
范围：
- 要改：`internal/view/env/phone.go`（新增 `SegmentStrip`）、`internal/view/polish_test.go`（高度与选中项可见的测试）、`docs/phone-ui.md`（通用一段补一句）
- 不许碰：各页面目录
- 可参照：同文件的 `Segmented`；`internal/view/stats/phone.go` 的 `dimsScroll` 横向滑动
完成标准：
- [ ] 两种外观下每段高度 ≥ 34、整条高度与 `Segmented` 相同，选中末项时它在可见范围内，有测试
- [ ] `go test ./internal/view/env ./internal/view -run "Segment|DesignScales"` 通过
