# T05 改或关同步口令时重新封装 data/
指派：opus　　依赖：T04
背景：数据密钥由 syncKey 派生；口令变化后，云端的数据包必须随之重新封装，或被停用（spec §设计 3「修改或关闭同步口令」，开放问题 4）。
范围：
- 修改 `internal/app/configseal.go` 的 `SetSyncPassphrase` 路径：改口令时重新封装 `data/` 全部文件并重写 manifest（generation+1）；关闭口令时在 manifest 中标记 `disabled`
- 被扣留（`ErrSyncHeld`）时的行为与 `lanflow.yaml` 一致
- 新测试放在 `internal/app/databundle_seal_test.go`
- 不许碰：`syncfile/seal.go` 的格式
完成标准：
- [ ] `go test ./internal/app -run 'DataBundle.*Passphrase|SyncPassphrase'` 通过
- [ ] `go test ./internal/app -run ConfigSeal` 通过（确保现有行为不变）
