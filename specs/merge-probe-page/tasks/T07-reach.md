# T07 更多服务的判定表
指派：sonnet　　依赖：T01
背景：spec §10。只判断能否连上，不推断地区限制或账号权益。
范围：
- 新建 `internal/app/reach.go` 与 `reach_test.go`：8 项服务的请求、判据和一个接收 `*http.Client`、逐项回调结果的运行函数；复用 `unlock.go` 的请求辅助
- 并发上限 4，单项 10 秒，不重试，不跟随跳转，User-Agent 用现有默认值；必须核对正文或响应头标记，只看状态码会把拦截页当成功
- 文案走 `i18n.T`，英文条目加在 `internal/i18n/en_app.go`
- 不接入 API（T13 接入）；不改 `unlock.go` 的判定；不许碰其他文件
完成标准：
- [ ] `go test -run 'Reach|Unlock' ./internal/app && go test ./internal/i18n` 通过，包含 `TestReachJudges`
