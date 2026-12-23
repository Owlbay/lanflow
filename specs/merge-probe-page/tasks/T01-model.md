# T01 检测用到的全部模型类型
指派：sonnet　　依赖：无
背景：spec §2、§3、§9。先把类型定下来，后面的包才能并行写。
范围：
- 要改：`internal/model/probe.go`（spec §2、§3 里的全部新类型和常量，含 `ProbeRun`、`StabilityReport`、`ProbeList`、`ProbeHistory`；`ProbeState` 与 `IPReport` 的新增字段）、`internal/model/model.go`（只加 `LeakUnknown`）
- 不加 `Settings.Probe`（T02）。旧字段、`RiskInfo`、`Native*` 本卡保留，T15 删除
- 注释写清每个字段缺失时的含义；RPC 走 JSON，切片和指针要能往返
- 不许碰：其他目录
完成标准：
- [ ] `go build ./... && go vet ./internal/model && go test ./internal/model ./internal/rpc/... ./internal/app/remote` 通过
