# T06 节点与链式代理的弹窗
指派：opus　　依赖：T02、T03
背景：添加节点菜单 12 项；链路一行挤三个按钮。
范围：
- 要改：`internal/view/proxies/`：spec §8.2、§8.4 中 `proxies/` 的各项；§9 前三行
- 要改：直接写 `Background(k.Track)` 的底色换成浮层令牌（深色弹窗里与底同色）：`proxies/chains.go`
- 不许碰：代理页列表和卡片
完成标准：
- [ ] 十一种协议都能从表单里添加，有测试
- [ ] 链路列表和编辑是一个面板的两层，返回时改动不丢，有测试
- [ ] `go test ./internal/view/proxies ./internal/view` 通过
- [ ] `TestDialogCloseWords`、`TestDialogMaxTwoButtons` 对这些文件通过
