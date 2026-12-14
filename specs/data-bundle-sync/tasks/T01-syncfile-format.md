# T01 数据包格式：manifest、加密文件、.lanflow 包
指派：opus　　依赖：无
背景：spec §设计 1、2 中 `internal/syncfile` 的格式层，是其余所有卡的基础。只包含纯函数，不碰 app。
范围：
- 新建 `internal/syncfile/databundle.go`、`internal/syncfile/lanflowpack.go` 及对应的 `_test.go`
- 实现 `DeriveDataKey`、`DataKeyCheck`、`SealDataItem`、`OpenDataItem`、`DataItemMAC`、`DecodeDataManifest`、`DataManifest.Encode`、`PackLanflow`、`UnpackLanflow`
- 新错误的文字走 i18n，加在新文件 `internal/i18n/en_databundle.go`
- 不许碰：`doc.go`、`codec.go`、`seal.go` 的现有行为
- 可参照：`seal.go`（AES-GCM、AAD）、`backup_envelope.go`（HKDF、参数校验、哨兵错误）
完成标准：
- [ ] `go test ./internal/syncfile -run 'Data|LanflowPack'` 通过，覆盖 spec 验收第 1 条列出的全部情形
- [ ] `go test ./internal/syncfile ./internal/i18n` 通过
- [ ] `go vet ./internal/syncfile` 无输出
