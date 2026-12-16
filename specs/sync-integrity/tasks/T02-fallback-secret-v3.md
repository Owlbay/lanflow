# T02 无钥匙串兜底密码文件 v3 与迁移
指派：opus　　依赖：无
背景：spec §设计 5（L-1）。与其他卡互不相干，可并行。
范围：
- `internal/app/backup.go`：`lfsec:v3:` 的加解密、`installKey`（`<数据目录>/secret.key`）的读取与创建
- `internal/app/configsecrets.go`：`fetchSecret` 读到 v1/v2 时迁移为 v3；读取时修正权限；`writeSecret` 写 v3
- 核对 `internal/app/diag.go`、`internal/app/settingsio.go`、WebDAV 备份与 `.lanflow` 导出不会带上 `secret.key` 或兜底密码文件；若会，显式排除
- 测试：`internal/app/feat2_test.go` 现有的 `TestWebDAVPasswordFileFallback` 保持通过；新增测试名以 `FallbackSecret` 开头
- 新的面向用户文字（若有）走 i18n，英文条目加到 `internal/i18n/en_app.go`
- 不许碰：`internal/app/configsync.go`、`configseal.go`、`databundle*.go`、`internal/syncfile/**`、`internal/model/**`
- 可参照：现有 `obfuscateWithDir` / `deobfuscateWithDir`
完成标准：
- [ ] `go test ./internal/app -run 'FallbackSecret|WebDAVPasswordFileFallback' -count=1` 通过，覆盖 spec 验收第 4 条
- [ ] `go test ./internal/i18n -count=1` 通过；`go vet ./internal/app` 无输出；`GOOS=windows go build ./...` 通过
