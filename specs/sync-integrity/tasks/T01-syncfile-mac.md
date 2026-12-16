# T01 syncfile：lanflow.yaml 的 MAC/序号与数据包清单 MAC
指派：opus　　依赖：无
背景：spec §设计 1、§设计 4 的格式层（纯函数），T03、T04 在此之上接入 app。
范围：
- `internal/syncfile/seal.go`：`Encryption` 增加 `Seq`、`MAC` 字段（`Validate` 不要求它们存在；`MAC` 存在时校验为 64 位 hex）
- 新建 `internal/syncfile/filemac.go` 与 `filemac_test.go`：`FileMACKey`、`StampDoc`、`VerifyDoc`、`Unstamped`，错误 `ErrFileUnsigned`、`ErrFileNoMAC`、`ErrFileBadMAC`
- `internal/syncfile/databundle.go`：`DataManifest.MAC` 字段、`SignDataManifest`、`VerifyDataManifest`、`ErrDataManifestUnsigned`、`ErrDataManifestBadMAC`；`DecodeDataManifest` 校验 `mac` 存在时为 64 位 hex；测试加到 `databundle_test.go`
- 新错误文字走 i18n：英文条目加到 `internal/i18n/en_syncseal.go`（lanflow.yaml）与 `internal/i18n/en_databundle.go`（清单）
- 不许碰：`internal/app/**`、`doc.go` 与 `codec.go` 的编解码行为
- 可参照：`seal.go`（HKDF 之外的 AEAD 用法）、`databundle.go` 的 `DeriveDataKey`（HKDF）、`DataItemMAC`
完成标准：
- [ ] spec 验收第 1 条的测试（`go test ./internal/syncfile -run 'FileMAC|StampDoc|VerifyDoc|Unstamped|ManifestMAC' -count=1`）通过，其中「完整文档解码再编码字节一致」的测试文档含设置、YAML 与 JS 覆写、规则、订阅（封装链接）、手动节点（封装凭据）、链式代理、封装的 WebDAV 密码
- [ ] `go test ./internal/syncfile ./internal/i18n -count=1` 通过
- [ ] `go vet ./internal/syncfile` 无输出
