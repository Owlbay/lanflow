# T02 说明行、等待与未允许、设置 › 授权
指派：opus　　依赖：T01、dialogs/T01、dialogs/T02
背景：用户看到的部分统一做一次，后面每一项直接用。
范围：
- 要改：`internal/view/env/` 新增授权说明行、确认框内容、等待和未允许的样子
- 要改：`internal/view/settings/` 新增「授权」分栏（桌面、平板、手机）与搜索词
- 要改：spec §1.1、§1.3、§1.5、§4
- 要改：四种语言文案；离屏快照
- 不许碰：`internal/app/` 的功能逻辑
- 参照：`internal/view/settings/page.go` 的分栏写法；`internal/view/env/tun.go` 的确认流程
完成标准：
- [ ] 分栏只列用过的项，空时写「还没有用到系统授权」，有测试
- [ ] 确认框默认焦点在「取消」，关掉后焦点回到触发它的控件，有测试
- [ ] `go test ./internal/view/... ./internal/i18n` 通过
