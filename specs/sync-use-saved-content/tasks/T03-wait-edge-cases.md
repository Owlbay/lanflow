# T03 等待内容：manifest 尚未下载时也等待；更新成功后结束等待
指派：opus　　依赖：T01（已完成）
背景：spec「已拍板决策」第 6、7 条。T01 已实现「等待同步内容」，这张卡补两种边界情况。
范围：
- 要改：`internal/app/databundle.go`（`bundleContentIDs` 及其调用处：同步文件夹有 `data/`，但 manifest 读不到、是 iCloud 占位文件或正在下载时，新来的链接订阅也进入等待，退出仍靠 10 分钟兜底；需要时请求 iCloud 下载 manifest，可参照 `askDownload` 和 `icloud_apple.go`）、`internal/app/configapply.go`、`internal/app/subs.go`（订阅更新成功就调用 `endContentWait`，`UpdateSubscription`、`updateSubClaimed` 等成功路径都要覆盖）、`internal/app/syncedcontent_test.go`
- 不许碰：`internal/view/**`、`docs/**`、`internal/syncfile/**`
完成标准：
- [ ] 新测试：有 `data/` 但没有 manifest（或只有占位文件）时，新订阅进入等待而不是立即下载
- [ ] 新测试：等待期间手动更新成功，等待结束，10 分钟后不再下载
- [ ] `go test ./internal/app -run 'SyncedContent|DataBundle|ConfigSync|Seal|Subscription' -short -race` 通过；`GOOS=windows go build ./...`、`GOOS=linux go build ./...` 通过
