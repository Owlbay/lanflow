# T05 直连列表、抓包保存入口与英文页头
指派：sonnet　　依赖：无
背景：spec §设计 5 前三行，结论见已拍板决策 5–7。
范围：
- 要改：`internal/view/proxies/page.go`、`internal/view/capture/page.go`、`editor.go`、`conns.go`、`internal/view/conns/page.go`、相应测试、`docs/design.md` 与 `docs/capture.md` 的对应句子
- 不许碰：`internal/view/kit.go`、`internal/view/conns/rows.go`
- 可参照：`conns/page.go` 现有的「⋯」菜单
完成标准：
- [ ] `TestDirectListReadable`、`TestEnglishHeaderStatus` 通过
- [ ] 抓包编辑页只有一个主按钮，点「完成」会保存，有测试
- [ ] `go test ./internal/view/proxies ./internal/view/capture ./internal/view/conns ./internal/view` 通过
