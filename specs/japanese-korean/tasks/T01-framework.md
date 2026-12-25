# T01 词条目录支持多种语言
指派：opus　　依赖：无（`fix/i18n-backend-errors` 已合并）
背景：现在的目录写死中英两种。其他卡都建立在这张卡的注册函数和测试上。
范围：`internal/i18n/{i18n,message,catalog_test,dup_test,message_test}.go`。不改任何 `en_*.go` 的译文，不改 `internal/view`。
要点：按 spec「语言」「词条」「分阶段启用」；`isEN` 换成当前语言；测试对每种语言执行，`pending` 里的语言不查齐全，但查动词、重复、多余 key 和用字（决策 6）。
完成标准：
- [ ] `go test -race ./internal/i18n` 通过，含新测试：四种代码的 `Normalize`、`FromSystem`、`Tag`、`Autonym`，缺词条先退英文，切换语言后 `Message` 不返回旧语言
- [ ] `go test ./internal/view ./internal/profile` 通过，中英输出不变
