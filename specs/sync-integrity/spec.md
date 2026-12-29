# 同步完整性：lanflow.yaml 认证、数据包清单认证、无钥匙串兜底密钥
状态：已完成，遗留和没验证的见文末「完成情况」

对应 issue：#141（H-1）、#144 中的 M-4、L-1。审计基线 fe56459，本 spec 基于分支 `fix/sync-security-hardening`（PR #145）之上的代码。

## 目标

能写同步文件夹的一方（共享的 iCloud 账号、被同步的网盘目录、同机其他程序）目前可以：

- 改写 `lanflow.yaml` 的明文部分（设置、覆写含 JS 脚本、规则、订阅），开启自动同步的设备会**直接加载**，从而劫持流量和 DNS（H-1）；
- 改写 `data/manifest.json` 的元数据，写墓碑删除本机数据、重放旧条目、或把数据包标成停用（M-4）；
- 读取没有钥匙串的设备上的兜底密码文件，由公开信息即可解出（L-1）。

做完后：

1. 设了同步口令的设备之间，`lanflow.yaml` 带整份文件的 MAC 和递增序号，验证通过才自动加载；被篡改、被剥掉 MAC、被回滚的文件不会自动加载。
2. 没设口令、或本机无法验证（锁定、旧版本写的）时，外部改动**挂起等待用户确认**：设置页和通知显示差异，用户点「加载」才生效，或选择用本机配置覆盖。
3. 数据包清单带 MAC，并拒绝代数（generation）回退；未通过验证的清单不触发自动同步，只能由用户查看计划后手动确认。
4. 兜底密码文件改为由每台机器的随机安装密钥参与派生，旧的 v1（XOR）和 v2 文件读取后自动迁移。

## 非目标

- 不改 `format`（仍为 1），不改 `.lfd` 加密格式、`DataManifestVersion`（仍为 1）。
- 不对未设口令的文件做任何「认证」：没有共享密钥就无法认证，只做「挂起等确认」。
- 不改 `.lanflow` 导出包、WebDAV 备份格式。
- 不让 agent 绕过确认：确认挂起的改动只能在窗口里做（`LevelUI`）。
- 不改手动同步语义：用户主动拉取（`SyncConfigNow` pull / both）、开启同步时选「使用文件中的配置」、`ResolveConfigConflict`、`ImportConfigFile`、窗口里的 `ApplyConfigFile`，都是用户本人的决定，照常加载，不走挂起。
- 不防御能读写整个数据目录的本机攻击者（L-1 只消除「单独拿到密码文件即可解出」）。

## 约束

- **兼容旧版本**：旧版本解码时遇到 `encryption.mac`、`encryption.seq` 只给「未知的键，已忽略」警告（已用当前解码器验证），清单多出的 `mac` 字段被 JSON 忽略。旧版本写回的文件会丢掉这两个键，新版本把它当作「未验证」挂起，不报错。
- **混合版本的代价可接受**：在所有设备升级之前，旧设备写的改动在新设备上需要点一次确认。文档要写明。
- **不得丢数据**：挂起期间本机不覆盖这份文件（与现有「扣留」一致），本机配置改动也暂不写入；用户可以「加载」或「用本机配置覆盖文件」。
- **常数时间比较** MAC；MAC 子密钥用 HKDF 与加密密钥分离。
- 宿主机只跑改动到的包的测试（见 memory：不跑 `./...`、不跑启动 bin/mihomo 的包），不在宿主机启动 Lanflow。
- 面向用户的文字走 i18n，英文条目放进 `internal/i18n/en_*.go`；改了文字必须跑 `go test ./internal/i18n`。
- 新增 API 方法必须更新 `internal/app/api.go`、`internal/app/fake`、`internal/rpc/levels.go`，并运行 `go generate ./internal/app/remote/...` 重新生成 `client_gen.go` 与 `manifest_gen.go`。

## 设计

### 1. lanflow.yaml 的 MAC 与序号（`internal/syncfile`）

`Encryption` 增加两个字段（只在有 `encryption` 块时存在）：

```go
Seq int    `sync:"seq,omitempty"` // 写入序号，每次以新内容写文件时 +1
MAC string `sync:"mac,omitempty"` // hex HMAC-SHA256，见下
```

- MAC 子密钥：`macKey = HKDF-SHA256(syncKey, salt=nil, info="lanflow-yaml-mac-v1", 32)`。
- 被认证的内容：`body = Encode(doc，其中 Encryption.MAC = "")`，即包含 `seq` 在内的规范编码。
- `mac = hex(HMAC-SHA256(macKey, "lanflow.yaml/mac/v1\x00" ‖ body))`。
- 新增纯函数（文件名自定，放 `internal/syncfile/filemac.go`）：
  - `FileMACKey(syncKey []byte) ([]byte, error)`
  - `StampDoc(doc *Doc, syncKey []byte, seq int) error`：要求 `doc.Encryption != nil`，设置 `Seq`、算出并填入 `MAC`。
  - `VerifyDoc(doc Doc, syncKey []byte) error`：没有 `encryption` → `ErrFileUnsigned`；有块但 `MAC == ""` → `ErrFileNoMAC`；不匹配 → `ErrFileBadMAC`。
  - `Unstamped(doc Doc) []byte`：`Encode(doc，Seq=0、MAC="")`，用于「本机配置与文件内容是否相同」的比较。
- 验证依赖「解码再编码得到同样字节」。本卡必须用含设置、覆写（YAML 与 JS）、规则、订阅、手动节点、链式代理、封装值的完整文档测试这一性质。

### 2. 加载侧：自动加载只接受已验证的文件（`internal/app`）

**判定**（只用于自动路径：`checkSyncFile → loadExternal`，以及 `UnlockSync` 之后的重新加载）。外部内容（哈希不等于 `knownHash`）满足以下全部条件才算「已验证」：

1. 有 `encryption` 块，且本机密钥能打开它（`keyFor` 返回 key）；
2. `VerifyDoc` 通过；
3. `Seq >= 本机记录的该文件夹已接受的最大序号`（防回滚）。

否则「未验证」，原因码（`model` 常量）：

| 码 | 情形 |
|---|---|
| `unsigned` | 文件没有 `encryption` 块（未设口令） |
| `locked` | 有块，本机没有能打开它的密钥（未解锁或口令在别处改过） |
| `nomac` | 有块、本机有密钥，但没有 `mac`（旧版本写的，或被剥掉） |
| `badmac` | MAC 不匹配（被篡改） |
| `rollback` | MAC 正确但序号小于本机已接受的最大序号（重放旧文件） |

**未验证时**：不加载。走与「扣留」相同的保护（本机不覆盖这份文件，本机改动暂不写入），但状态是新的「待确认」：

- `ConfigSyncStatus.State = model.SyncStatePending`（新常量 `"pending"`）；
- `ConfigSyncStatus.Pending *model.SyncPending`：`Hash`（文件内容哈希）、`Reason`（上表的码）、`Detail`（给人看的一句话，i18n）、`Summary` 与 `Changed`（用 `applyDoc(plain, dryRun=true)` 的结果填，不含链接明文）；
- 同一个哈希只通知一次：`Notice{Kind:"error", Title: "同步文件有待确认的改动", Detail: …}`；
- 解码失败、`applyDoc` 校验失败等原有「拒绝」路径保持原样，判定只在解码成功之后、`applyDoc` 真正执行之前。

**确认**：新增 API

```go
// ConfirmSyncFile loads the sync file's pending change after the user has seen it.
// hash must be ConfigSyncStatus.Pending.Hash; a file changed since is refused (ErrSyncPendingChanged).
ConfirmSyncFile(hash string) (model.ConfigApplyResult, error)
```

级别 `LevelUI`。行为等同于现有的加载流程（`applyDoc` 非 dry run、`rememberHash`、`primeSeal`、`adoptWebDAVPassword` 等），并清除 `Pending`、释放扣留。若文件已验证且序号更大，同时更新本机记录的最大序号；未签名文件不改记录。

**拒绝**：不新增 API。用户用已有的「用本机配置覆盖文件」（`SyncConfigNow(SyncDirPush)`）；实现者需确认挂起期间 push 可用，并在 push 成功后清除 `Pending`。

**序号记录**：存进现有的 `syncPersist`（`<数据目录>` 下的同步状态文件），按文件夹路径（`syncPathKey`）记 `Seqs map[string]int`。只在加载或写入一个已验证、或由本机签名的文件后更新。

### 3. 写入侧

- 本机有密钥（`sealOn()` 且 `ss.key != nil`）时，写文件前 `StampDoc(doc, key, seq)`，其中 `seq = max(本机记录, 当前文件头里的 Seq) + 1`，写成功后记录 `seq`。
- **相同配置不重写**：现有「规范文本是否变化」的比较（`writeSyncFile` 的 `s.cs.canon`、`SyncConfigNow` 的 `fileHash == localHash`、加载后 `s.cs.canon = Encode(doc)` 等）一律改为比较 `Unstamped`，否则序号和 MAC 每次都不同，会无限重写。`knownHash` / `rememberHash` 仍记录实际文件字节的哈希。
- `primeSeal` 保存的头部副本不得把旧的 `MAC` 带进新文件：`sealDoc` 写入的头部清空 `MAC`，`Seq` 由上面的规则重新赋值。
- 锁定设备（有块无密钥）仍按现状透传封装值写文件，但无法签名：写出的文件不带 `mac`，其他设备会挂起确认。这是有意的，文档写明。
- 未设口令时文件不带 `encryption` 块，写入行为不变。

### 4. 数据包清单的 MAC 与防回滚（M-4）

`DataManifest` 增加 `MAC string \`json:"mac,omitempty"\``：

- 子密钥 `manifestKey = HKDF-SHA256(dataKey, salt=nil, info="lanflow-data-manifest-v1", 32)`。
- `mac = hex(HMAC-SHA256(manifestKey, Encode(m，其中 MAC=""))`，`Encode` 已是规范形式。
- 新增 `SignDataManifest(m *DataManifest, dataKey []byte)`、`VerifyDataManifest(m DataManifest, dataKey []byte) error`（缺失 → `ErrDataManifestUnsigned`，不符 → `ErrDataManifestBadMAC`）。
- 所有写清单的地方（`writeRemote`、`dataReseal` 的 `reseal` / `disable` / `restore` 等）写之前签名。
- 读取（`collectRemote`）：`CheckKey` 通过后验证 MAC；再比较 `m.Generation` 与本机 `dataSyncState.Generation`，更小即「回滚」。结果记在 `dataSnap` 上（原因码 `unsigned` / `badmac` / `rollback`，与第 2 节共用常量）。**计划照常生成**，便于用户查看。
- 自动同步（`dataSyncStep(auto=true)`）在清单未验证时**不自动应用**，做法与现有「冲突副本」相同：生成一条说明，通知一次，写进 `DataSyncStatus.Unverified`（新字段，给人看的一句话）。用户在设置里查看计划并确认（`DataBundleApply`）时照常应用。
- 未验证清单的 `Disabled` 标记仍按原样处理（最坏只是停止同步，不丢数据）。
- `bundleContentIDs` 只用于判断哪些内容在等待下载，不做验证（低风险，保持现状）。

### 5. 无钥匙串时的兜底密码文件（L-1，`internal/app/backup.go`、`configsecrets.go`）

- 新格式前缀 `lfsec:v3:`，结构同 v2（`salt16 ‖ nonce12 ‖ GCM 密文`，AAD 同 v2）。
- 密钥 `HKDF-SHA256(ikm = installKey ‖ fallbackMachineEntropy(dataDir), salt, info="lanflow-fallback-secret/v3", 32)`。
- `installKey`：`<数据目录>/secret.key`，32 字节随机数，权限 0600，首次写 v3 时创建（原子写入）。不进 WebDAV 备份、诊断包、`.lanflow` 导出（实现者需核对这些打包逻辑只挑指定文件，若是按目录打包则显式排除）。
- 读取：v3 需要 `installKey`，缺失或解不开返回 ""（视为没有密码，日志警告，与现在解不开时一致）。读到 v1 或 v2 且解出非空值时，立刻以 v3 重写该文件（迁移），失败只记日志。
- 写入一律 v3。
- POSIX 上读取时若文件权限含组或其他用户位，`chmod 0600`。
- 设置页现有的「经混淆后保存……并非加密」说明保留不变。

## 已拍板决策

| # | 决策 | 理由 |
|---|---|---|
| 1 | 未设口令时，外部改动挂起，等用户确认后才加载 | 用户选定。没有共享密钥就无法认证；挂起是唯一不改变同步模式、又能阻止静默劫持的做法 |
| 2 | spec 写完即定稿，直接派子代理实现，最后一起审 | 用户选定 |
| 3 | MAC 放在 `encryption` 块内，与口令绑定 | 只有有密钥时 MAC 才有意义；旧版本把它当未知键忽略，兼容 |
| 4 | 所有「未验证」情形（无口令、锁定、无 MAC、MAC 错、回滚）统一走挂起，不区分自动策略 | 一条规则覆盖降级攻击（剥掉 MAC、去掉加密块）和版本混用；实现与测试都简单 |
| 5 | MAC 覆盖除 `mac` 外的整份规范编码（含 `seq`） | 规范编码是现有比较的基础；覆盖全部字段，不需要维护「哪些字段要认证」 |
| 6 | 防回滚用写入序号，不用时间戳 | 设备时钟不可信；序号只需单调，并发写入由冲突副本机制处理（默认，可改） |
| 7 | 确认 API 为 `LevelUI`，拒绝复用「用本机配置覆盖文件」 | agent 能确认就等于没有确认；拒绝已有现成流程，不增加 API |
| 8 | 用户主动的加载路径（手动拉取、首次开启选文件、冲突副本、导入、窗口 ApplyConfigFile）不挂起 | 这些本身就是用户确认；挂起只针对后台自动加载 |
| 9 | 清单未验证时仍生成计划，只阻止自动应用 | 与冲突副本的处理一致，用户能看到将发生什么并手动确认（默认，可改） |
| 10 | 锁定设备照旧写文件但不签名 | 不写会让锁定设备的改动丢失；不签名让其他设备挂起确认，安全且可见（默认，可改） |
| 11 | L-1 用随机安装密钥参与派生，并自动迁移 v1/v2 | 消除「拿到单个文件即可由公开信息解出」；能读整个数据目录的攻击者不在防御范围（默认，可改） |
| 12 | 有待确认的改动时，agent（MCP、ctl）以非 dry run 调 `ApplyConfigFile` 加载同步文件本身（路径为空或等于同步文件）一律拒绝（`CodeDenied`），在 `internal/rpc/applyfile.go` 的 `applyFileRefuses` 中判定 | T03 发现 `ApplyConfigFile` 是 `LevelWrite`，否则 agent 能绕过决策 7 的确认 |
| 13 | 挂起原因为 `locked` 时，界面在挂起提示里给出「输入同步口令」入口 | 挂起文件不读取加密块，原「口令已在其他设备上修改」提示不再出现；解锁后文件会被验证并加载 |
| 14 | 用户手动确认（`DataBundleApply`）一个未验证清单的计划后，本机**总是重写并签名清单**，内容反映用户的选择：应用的条目照常；跳过的条目里，墓碑不保留，带内容的条目本机有就写本机版本，本机没有就不保留。不再用「记住已确认清单哈希」的做法 | 让确认产出一份与用户选择一致、已签名的清单，自动同步随即恢复，各设备不必各自确认；被塞入、被用户跳过的墓碑或旧条目不会被签名扩散。代价：混合版本期间，用户跳过的、旧版本设备的合法改动会被本机版本覆盖（默认，可改） |
| 15 | 写清单时 `Generation = max(本机记录, 清单) + 1` | 与 lanflow.yaml 序号规则一致；回滚场景下不会让其他设备再次判为回滚 |
| 16 | agent 把同步目录里的其他 yaml（包括挂起文件的副本）加载，不额外拦截 | 加载任意文件本就是需用户按连接确认的高影响操作，且 agent 本可自己写 yaml；决策 12 只堵住「直接加载挂起的同步文件」这条无感路径 |

## 开放问题

| # | 问题 | 不决定时的默认 |
|---|---|---|
| 1 | 挂起后是否也在概览页提示 | 与现有「输入同步口令」提示同处显示一行，点击进入设置 |
| 2 | 混合版本期间旧设备写入导致的反复确认是否需要「本次会话内自动信任」 | 不提供，文档说明升级所有设备即可消除 |

## 验收标准

- [ ] `go test ./internal/syncfile -run 'FileMAC|StampDoc|VerifyDoc|Unstamped|ManifestMAC' -count=1` 通过：覆盖签名/验证往返、篡改任一字段失败、剥掉 mac 报 `ErrFileNoMAC`、去掉块报 `ErrFileUnsigned`、换密钥失败、完整文档解码再编码字节一致、清单签名/验证/篡改/缺失
- [ ] `go test ./internal/app -run 'SyncIntegrity|SyncPending|ConfirmSyncFile' -count=1` 通过：两台设备（同口令）之间改动自动加载；篡改明文字段、剥掉 mac、删除 encryption 块、重放旧文件、未设口令的外部改动都进入 `pending` 且运行配置不变；`ConfirmSyncFile` 加载后状态恢复 `ok`；哈希不匹配被拒绝；push 覆盖后 `Pending` 清除；本机配置不变时不重写文件（写入次数不增加）
- [ ] `go test ./internal/app -run 'DataBundle.*(Unverified|Rollback|ManifestMAC)' -count=1` 通过：篡改清单墓碑、去掉 mac、降低 generation 时自动同步不应用，`DataSyncStatus.Unverified` 非空；手动 `DataBundleApply` 仍可应用；正常写入的清单带 mac 且自动同步照常
- [ ] `go test ./internal/app -run 'FallbackSecret|WebDAVPasswordFileFallback' -count=1` 通过：v1、v2 文件读取后被改写为 v3 且值不变；v3 在缺少 `secret.key` 时读不出；权限被修正为 0600（非 Windows）
- [ ] `go test ./internal/rpc ./internal/mcp ./internal/i18n ./internal/view/settings ./internal/app/remote -count=1` 通过；`ConfirmSyncFile` 为 `LevelUI`，MCP 工具列表里没有它
- [ ] `go vet ./internal/syncfile ./internal/app ./internal/rpc ./internal/view/...` 无输出；`GOOS=windows go build ./...`、`GOOS=linux go build ./...` 通过
- [ ] `docs/config-sync.md` 说明：口令文件的 MAC 与序号、挂起确认、混合版本的影响、清单认证、兜底密码文件 v3

## 完成情况
2026-12-29 对照代码、测试和提交记录核对，代码已落地。任务卡等过程文件已删除，需要时查 Git 历史：`git show c2610ddc:specs/sync-integrity/`。

- 已知限制：换到另一个同步文件夹、而那里的数据包代数较小时，会被当成回滚，确认一次即可（见 `docs/limitations.md`）。
