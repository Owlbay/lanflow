# T08 Apple / Windows 平台：协调读写与逐文件下载
指派：opus　　依赖：T04
背景：iCloud 的占位文件和并发写入在各平台表现不同（spec §设计 4、约束「iCloud 特性」）。
范围：
- `internal/app/datafs_ios.go`：基于 `NSFileCoordinator` 实现 `platformCoordinatedRead/Write`（cgo，参照 `icloud_ios.go` 的写法）
- `internal/app/icloud_darwin.go`、`icloud_ios.go`：占位文件改为对 `data/` 下每个文件逐个触发下载；新增「全部就绪」检测
- `internal/app/icloud_windows.go`：Files On-Demand 读取设 30 秒超时，超时记为 incomplete
- 不许碰：`databundle.go` 中的业务流程（只替换钩子）
完成标准：
- [ ] `go test ./internal/app -run 'ICloud|DataBundle'` 通过（临时目录模拟 `.x.icloud` 占位文件）
- [ ] `GOOS=windows go build ./...` 与 `scripts/build-ios.sh` 编译通过
- [ ] macOS VM 实机：对 `data/items` 下的文件「移除下载」后，计划显示「等待 iCloud 下载」，随后自动恢复
