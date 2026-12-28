# T03 消息存储
指派：opus　　依赖：T02
背景：窗口关着时的提示现在最多留 20 条、2 分钟。
范围：
- 要改：`internal/split/notices.go` 改为落盘的消息：待处理、最近、已读、忽略、清除与撤销
- 要改：手机在应用内存一份；`internal/app/api.go`、`internal/rpc/` 的读写接口
- 要改：spec §6
- 不许碰：`internal/view/`
- 参照：`internal/app/uistate.go` 的落盘方式
完成标准：
- [ ] `TestMessagesPersist` 通过；文件损坏时从空开始，不影响启动
- [ ] 消息不含内核日志、链接和密码，有测试
- [ ] `go test -race ./internal/split ./internal/app` 通过
