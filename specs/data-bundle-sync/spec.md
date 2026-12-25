# 数据包同步：订阅数据、聚合订阅一键迁移到 iCloud / 导出 / 冲突确认
状态：已定稿

## 目标

为在多台设备（macOS、iOS、Windows、Android、Linux）上使用 Lanflow 的用户，补上 `lanflow.yaml` 同步不到的那部分数据，使用户能：

1. **一键迁移到 iCloud（或任一同步文件夹）**：把本地文件订阅、聚合订阅、聚合模板，以及可选的链接订阅已下载内容，写进同步文件夹 `Lanflow/data/`。其他设备读取后，这些订阅会原样出现。
2. **一键导出到电脑**：把全部配置连同上述数据打包成单个 `.lanflow` 文件（默认端到端加密），可以在任意平台导入。
3. **冲突检查与确认**：迁移、导入和持续同步之前，逐项给出三方比较的结果。用户逐项或批量选择「保留本机 / 使用云端 / 两份都保留」并确认后才写入；确认之前不写任何东西。

做完之后：A 设备上导入的本地订阅和搭建的聚合订阅，在 B 设备上开启同步或导入 `.lanflow` 后即可直接使用，无需重新搭建。

现状对照（详见 `docs/config-sync.md`「同步什么，不同步什么」）：覆写列表、链接订阅元数据、自定义规则、手动节点、链式代理已经在 `lanflow.yaml` 里；**订阅内容 `profiles/<id>.yaml`、本地文件订阅、聚合订阅（`Source=aggregate`，`profiles/<id>.aggregate.json`）和 `aggregate-templates.json` 都不同步**。

## 非目标

- 不改 `lanflow.yaml` 的格式，`format` 仍为 1，也不往里加键。
- 不同步运行时数据：流量信息、更新时间、当前使用的订阅、统计、缓存、窗口状态。
- 不重复同步覆写：覆写已经在 `lanflow.yaml` 的 `overrides:` 里。唯一例外是本地订阅自带的旧式覆写（`overrides/*.yaml`），它随本地订阅项一起进入数据包。
- 不使用 iCloud 钥匙串（`kSecAttrSynchronizable`），原因见 `docs/config-sync.md`。
- Android 和 Linux 不实现 iCloud 客户端，只走自定义文件夹或 `.lanflow` 文件。
- 不做自动合并：同一项两边都改了，不合并内容，只让用户选择。

## 约束

- **兼容旧版本**：旧版本必须完全感知不到 `data/` 目录，`lanflow.yaml` 的读写行为不变。新版本在没有 `data/` 时，行为与现在一致。
- **安全**：订阅内容含节点凭据，聚合来源含订阅链接或粘贴的 YAML。数据包中的每个文件都必须加密，manifest 不得出现订阅名称、链接或节点信息。日志、诊断、`ConfigSyncStatus` 里不得出现明文、口令或密文（沿用 `applog.Redact` 的规则）。
- **原子与可恢复**：用户确认前不写入；会被覆盖的云端文件和本机数据先备份到 `<数据目录>/sync-backups/<时间>/`；本机应用失败时回滚到应用前的状态。
- **iCloud 特性**：文件可能只是占位文件（`.x.icloud`）、上传不完整，或出现冲突副本（`manifest 2.json`、`data 2/`）。读取方不得基于不完整的数据做决定。
- **体积**：单项不超过 20 MiB，数据包总量不超过 200 MiB；超出的项不写入，并在计划中标出。
- **权限级别**：会写入同步文件夹或本机数据的操作是危险级（`LevelDanger`），MCP 不开放；需要输入口令的操作是 `LevelUI`。
- **测试**：宿主机只跑改动到的包（`go test ./internal/syncfile ./internal/app ./internal/profile ./internal/i18n` 中相关的），不跑 `./...`，也不在宿主机上启动 Lanflow。GUI 和 iCloud 实机验证在 Parallels VM 中进行。
- 面向用户的文字一律走 i18n；改了文字必须跑 `go test ./internal/i18n`。

## 设计

### 1. 目录与文件

```
<同步文件夹>/                      # iCloud: .../com~apple~CloudDocs/Lanflow/ ；或自定义文件夹
  lanflow.yaml                     # 不变
  data/
    manifest.json                  # 最后写；明文 JSON，不含任何可识别内容
    items/<kind>-<id>.lfd          # 每项一个加密文件
```

**Item kind**（种类）与明文内容（加密前为 JSON）：

| kind | id | 明文内容 | 说明 |
|---|---|---|---|
| `local` | 订阅 ID | `{sub: model.Subscription(去掉运行时字段), content: base64, legacyOverride: string}` | 本地文件订阅：元数据、内容和旧式覆写；`FilePath` 置空 |
| `aggregate` | 订阅 ID | `{sub: model.Subscription(去掉运行时字段), spec: model.AggregateSpec}` | 聚合订阅；内容不打包，各设备按 spec 重新生成 |
| `template` | 模板 ID | `model.AggregateTemplate` | 聚合模板逐个同步 |
| `content` | 订阅 ID | 原始内容字节 | 链接订阅的已下载内容，仅当 manifest `options.includeContent=true` 时才有 |

**加密文件 `.lfd`**：`"LFD1"` 魔数（4 字节）‖ 12 字节随机 nonce ‖ AES-256-GCM 密文。AAD 为 `lanflow-data/v1/<kind>/<id>`。

**数据密钥**：`dataKey = HKDF-SHA256(syncKey, salt=nil, info="lanflow-data-v1")`，其中 `syncKey` 是由同步口令派生、存放在本机钥匙串 `sync-key` 里的 32 字节密钥（见 `configseal.go`）。

**manifest.json**：

```json
{
  "format": "lanflow-data",
  "v": 1,
  "generation": 42,
  "keyCheck": "<base64(HMAC-SHA256(dataKey, \"lanflow-data-check\"))[:16]>",
  "options": {"includeContent": false},
  "writtenAt": "2026-12-14T10:00:00Z",
  "device": "<os.Hostname，仅展示>",
  "items": [
    {"kind":"local","id":"a1b2c3d4","fileSha256":"…","mac":"…","size":12345,"modifiedAt":"…"},
    {"kind":"aggregate","id":"…","deleted":true,"modifiedAt":"…"}
  ]
}
```

- `fileSha256`：`.lfd` 文件字节的 SHA-256，用来判断文件是否已经传完整。
- `mac`：`HMAC-SHA256(dataKey, kind‖0‖id‖0‖明文)`，用于比较内容是否变化。用 HMAC 而不是明文哈希，是为了不泄露内容的相等性。
- `deleted`：墓碑，保留 30 天后清除。

**本机基准状态**：`<数据目录>/data-sync-state.json`，记录 `{generation, items: {"<kind>/<id>": mac}}`，即本机上一次成功同步时每项的 MAC，作为三方比较的基准。基准只存在本机，因为每台设备的基准不同。

### 2. 包与类型（接口签名为约定，实现可调整内部细节）

`internal/syncfile`（纯函数，不碰 app）：

```go
// databundle.go
type DataKind string // "local" | "aggregate" | "template" | "content"
type DataManifest struct { Format string; V, Generation int; KeyCheck string; Options DataOptions; WrittenAt time.Time; Device string; Items []DataEntry }
type DataOptions struct { IncludeContent bool }
type DataEntry struct { Kind DataKind; ID string; FileSha256, MAC string; Size int64; ModifiedAt time.Time; Deleted bool }
func DeriveDataKey(syncKey []byte) ([]byte, error)
func DataKeyCheck(dataKey []byte) string
func SealDataItem(dataKey []byte, kind DataKind, id string, plain []byte) ([]byte, error)
func OpenDataItem(dataKey []byte, kind DataKind, id string, file []byte) ([]byte, error)
func DataItemMAC(dataKey []byte, kind DataKind, id string, plain []byte) string
func DecodeDataManifest(b []byte) (DataManifest, error) // 拒绝 v>1、未知 format、重复项、无效 ID
func (m DataManifest) Encode() []byte                   // 规范形式：按 kind、id 排序

// dataplan.go —— 三方比较
type DataSide struct { MAC string; Deleted, Present bool }
type DataState string // same | localOnly | remoteOnly | localChanged | remoteChanged | conflict | localDeleted | remoteDeleted | kindMismatch | tooLarge | incomplete
type DataPlanItem struct { Kind DataKind; ID, Name string; Local, Remote DataSide; Base string; State DataState; Default DataChoice; Allowed []DataChoice; Problems []string }
type DataChoice string // keepLocal | useRemote | keepBoth | skip
func PlanData(local, remote map[string]DataSide, base map[string]string) []DataPlanItem

// lanflowpack.go —— .lanflow 导出包
func PackLanflow(yaml []byte, items []PackItem) ([]byte, error)           // zip：lanflow.yaml + data/<kind>-<id>.json（明文 JSON）+ pack.json
func UnpackLanflow(zip []byte) (yaml []byte, items []PackItem, err error) // 防 zip slip、单项和总量上限
```

`internal/profile`（导出导入数据项，处理静态加密 Vault）：

```go
// bundle.go
type BundleItem struct { Kind string; ID, Name string; Plain []byte }
func (s *Store) BundleItems(includeContent bool) ([]BundleItem, error) // 解开 Vault 字段
func (s *Store) ApplyBundleItem(it BundleItem, newID string) error      // newID!="" 时作为副本另存
func (s *Store) DeleteBundleItem(kind, id string) error
```

`internal/app`（服务接口，进 RPC 清单）：

```go
func (s *Service) DataBundlePlan(includeContent bool) (model.DataPlan, error)           // LevelRead；只读，不写任何东西
func (s *Service) DataBundleApply(planID string, choices map[string]string) (model.DataApplyResult, error) // LevelDanger
func (s *Service) ExportLanflowPack(path, passphrase string, includeSecrets bool) error   // LevelUI；passphrase=="" 表示明文，需界面二次确认
func (s *Service) ImportLanflowPackPlan(path, passphrase string) (model.DataPlan, error)  // LevelUI
func (s *Service) ImportLanflowPackApply(planID string, choices map[string]string) (model.DataApplyResult, error) // LevelDanger
```

`internal/model/databundle.go`：`DataPlan{ID string; Items []DataPlanItem; Warnings []string; Target string(“icloud”|“folder”|“pack”)}`、`DataApplyResult{Applied, Skipped int; BackupDir string; Errors []string}`。`ConfigSyncStatus` 增加 `Data DataSyncStatus{Enabled bool; Generation int; Pending int; Conflicts int; Error string}`。

错误（i18n）：`ErrDataNeedsPassphrase`（未设同步口令或未解锁）、`ErrDataPlanStale`（计划生成后两侧有变化）、`ErrDataKeyMismatch`（`keyCheck` 不符，口令已在别处修改）、`ErrDataForeign`（`v` 高于本版本）、`ErrDataIncomplete`（文件未下载或不完整）。

### 3. 关键流程

**迁移 / 同步（Plan → 确认 → Apply）**

1. 预检：同步已开启且位置可用；同步口令已解锁（否则返回 `ErrDataNeedsPassphrase`）；`data/manifest.json` 若存在，先解码，检查 `v` 和 `keyCheck`；占位文件调用平台下载钩子，未就绪返回 `ErrDataIncomplete`。
2. 收集三方：本机（`Store.BundleItems` → MAC）、远端（manifest，加上用 `fileSha256` 校验过的文件）、基准（`data-sync-state.json`）。
3. `PlanData` 生成逐项计划；计划连同两侧快照的指纹存在内存里，以 `planID` 标识，10 分钟后过期。
4. 界面展示：分组为「冲突 / 将上传 / 将下载 / 将删除 / 已一致 / 有问题」；冲突项默认 `skip`，必须由用户选择；支持批量选择。
5. `Apply(planID, choices)`：重新收集快照，指纹不一致就返回 `ErrDataPlanStale`。然后：
   - 备份将被覆盖的远端文件和本机项到 `sync-backups/<时间>/`；
   - 本机侧：逐项应用，失败时回滚已应用的项；
   - 远端侧：写入 `.lfd`（临时文件加 rename）；
   - 最后写 `manifest.json`，`generation+1`；
   - 回读校验 `fileSha256`；
   - 更新 `data-sync-state.json`。
6. `keepBoth`：远端那份以新 ID 和「（副本）」后缀名存入本机，本机那份照常上传。

**导出 `.lanflow`**：`lanflow.yaml` 由 `ExportSettings` 的同一路径生成；`includeSecrets` 为真时写入明文链接和凭据，否则写引用。数据项以明文 JSON 放进 zip（不使用 `dataKey`，因为导出包要能在没有同步口令的设备上导入），然后整个 zip 用 `syncfile.SealBackupEnvelope` 和导出口令加密。用户选择明文导出时跳过加密。

**导入 `.lanflow`**：解封、解包，与本机做两方比较（没有基准，所以两边都存在且不同就算冲突），后续确认流程与迁移相同。`lanflow.yaml` 部分走现有的 `ImportSettings` 合并逻辑。

**修改或关闭同步口令**：`SetSyncPassphrase` 改口令时，用新密钥重新封装 `data/` 下的全部文件并重写 manifest；关闭口令时，数据包随之停用（manifest 保留，标记 `disabled`，其他设备显示提示），因为数据包不能以明文存在于云端。

**持续同步（阶段三）**：`configsync.go` 的轮询只看 `data/manifest.json` 的大小和修改时间；变化稳定 1.5 秒后生成计划。没有冲突、且只有单侧变化的项，在自动同步模式下直接应用；有冲突时进入横幅加确认对话框。手动同步模式下只提示有待同步的项。本机数据变化后约 1 秒写出，与 `lanflow.yaml` 的写出各自独立。

### 4. 平台

| 平台 | 迁移目标 | 占位与协调 | 导出 / 导入 |
|---|---|---|---|
| macOS | iCloud 或自定义文件夹 | 对每个 `.lfd` 和 manifest 的占位文件逐个 `brctl download` | `mygo.Dialog.Save/Open` |
| iOS | iCloud 容器或书签授权的文件夹 | 读写经 `NSFileCoordinator`；占位文件用 `startDownloadingUbiquitousItem`；只在前台执行 | `Dialog.Save`（系统文件导出）/ `Open` |
| Windows | iCloud for Windows 或自定义文件夹 | Files On-Demand：读取时由系统触发下载，读取超时（30 秒）记为 `incomplete` | 保存 / 打开对话框 |
| Android | 自定义文件夹（SAF 树）；不显示 iCloud | SAF 读写桥接 | `ACTION_CREATE_DOCUMENT` / `OPEN_DOCUMENT`（mygo `HostImpl.kt` 已有） |
| Linux | 自定义文件夹；不显示 iCloud | 无 | 保存 / 打开对话框 |

平台钩子统一在 `internal/app/icloud_*.go` 中：现有的 `platformDownloadICloud(path)` 扩展为逐文件调用；新增 `platformCoordinatedRead(path) ([]byte, error)` 和 `platformCoordinatedWrite(path string, b []byte) error`，非 iOS 平台的默认实现为普通读写加原子 rename。

## 已拍板决策

| # | 决策 | 理由 |
|---|---|---|
| 1 | 新增数据放在 `data/` 目录，不放进 `lanflow.yaml` | 旧版本写回时会丢掉未知的键，提高 format 又会让旧版本整份拒绝；单独的目录对旧版本完全不可见 |
| 2 | 每项一个文件，manifest 最后写 | 冲突粒度到单个订阅；manifest 充当提交点，读取方只信任 manifest 与文件哈希一致的项 |
| 3 | 必须设置并解锁同步口令才能启用数据包 | 内容含凭据，必须加密；钥匙串放不下 MB 级的数据，跨平台也只有口令可以共享 |
| 4 | 数据密钥由 `syncKey` 经 HKDF 派生（`info=lanflow-data-v1`） | 与 `lanflow.yaml` 字段加密的密钥分开，避免跨格式重用同一个密钥 |
| 5 | manifest 只存 HMAC 和文件哈希，不存名称 | 云端可能被第三方读取，名称和内容相等性都不应泄露 |
| 6 | 三方比较的基准存在本机 `data-sync-state.json` | 基准天然属于单台设备；存在云端会被其他设备改写 |
| 7 | 删除用墓碑表示，保留 30 天 | 没有墓碑，删掉的项会被另一台设备当作「远端新增」复活 |
| 8 | 冲突项默认 `skip`，必须显式选择；`kindMismatch` 只允许 `keepBoth` 或 `skip` | 符合「用户确认」，不替用户丢数据 |
| 9 | Apply 要求 planID，快照变化时返回 `ErrDataPlanStale` | 保证执行的就是用户看到并确认的计划 |
| 10 | 聚合订阅只同步 spec 和元数据，不同步生成的内容 | 内容可以由 spec 确定性地重新生成；来源为 `sub` 的引用依赖共享 ID |
| 11 | 覆写不进数据包（旧式覆写除外） | 已在 `lanflow.yaml` 中，避免出现两个数据源 |
| 12 | `.lanflow` 中的数据项以明文进 zip，整包再用导出口令加密 | 导出包要能在没有同步口令的设备上导入，复用现成的 `backup_envelope` |
| 13 | 写操作为 `LevelDanger`，只读计划为 `LevelRead`，需要口令的为 `LevelUI` | 与 `SetConfigSync`、`ResolveConfigConflict`、`ImportConfigFile` 的分级一致 |
| 14 | Android 和 Linux 不显示 iCloud 选项 | 这两个平台没有原生 iCloud 客户端，走自定义文件夹或 `.lanflow` 文件 |
| 15 | 链接订阅的已下载内容默认不带（`includeContent=false`）（默认，可改） | 各设备可以自行下载，避免体积大和频繁冲突；选项记在 manifest 中，所有设备一致 |
| 16 | 迁移后 `data/` 持续同步（阶段三），遵循自动 / 手动同步开关（默认，可改） | 一次性迁移之后数据会再次分叉；与 `lanflow.yaml` 的同步体验保持一致 |
| 17 | 单项上限 20 MiB，总量上限 200 MiB（默认，可改） | 防止异常订阅撑爆 iCloud 空间，也防止恶意包耗尽内存 |

## 开放问题

| # | 问题 | 不决定时的默认 |
|---|---|---|
| 1 | mygo 在 Android 上 `OPEN_DOCUMENT_TREE` 返回的是 `content://` URI 还是可读写的路径？ | T09 先调研；若只能拿到 URI，则需在 mygo 插件里新增 SAF 读写桥接；在桥接完成前，Android 只支持 `.lanflow` 导出和导入 |
| 2 | iOS 后台被挂起时迁移中断，如何恢复？ | 只在前台执行；manifest 最后写，中断时云端仍是旧的一代，下次重新生成计划即可 |
| 3 | 本地订阅的 `FilePath` 在其他设备上没有意义 | 置空；界面上显示为「来自其他设备」 |
| 4 | 关闭同步口令后，已在云端的数据包如何处理？ | manifest 标记 `disabled`，不删除文件，由用户在设置中手动清除 |

## 验收标准

- [ ] 运行 `go test ./internal/syncfile -run 'Data|LanflowPack'`，期望通过。需覆盖：封装和解封的往返；把密文挪到其他 kind 或 id 时解密失败；`keyCheck` 不符时报错；manifest 规范形式稳定；拒绝 `v=2`；zip slip 和超限被拒绝。
- [ ] 运行 `go test ./internal/syncfile -run PlanData`，期望通过。需覆盖表格中的全部 `DataState`，含墓碑和 `kindMismatch`。
- [ ] 运行 `go test ./internal/profile -run Bundle`，期望通过。需覆盖：Vault 静态加密下的 `BundleItems` 与 `ApplyBundleItem` 往返；以副本 ID 另存。
- [ ] 运行 `go test ./internal/app -run DataBundle`，期望通过。用两个临时数据目录加一个临时同步目录模拟两台设备，覆盖：A 迁移后 B 计划显示「将下载」，Apply 后本地订阅和聚合订阅出现且内容一致；两边都改时为 `conflict`，且默认不写；计划生成后改动远端得到 `ErrDataPlanStale`；未解锁时得到 `ErrDataNeedsPassphrase`；Apply 中途失败时本机回滚，备份目录存在；旧版本视角（只读 `lanflow.yaml`）的结果不变。
- [ ] 运行 `go test ./internal/app -run LanflowPack`，期望通过。需覆盖：加密导出后导入往返；口令错误时报错；明文导出不含 `enc:` 且可以导入。
- [ ] 运行 `go test ./internal/app -run 'DataBundle.*Passphrase'`，期望通过。需覆盖：改口令后 `data/` 全部重新封装，另一台持有旧密钥的设备得到 `ErrDataKeyMismatch`。
- [ ] 运行 `go test ./internal/rpc ./internal/app/remote`，期望通过。新方法出现在 manifest 中，级别与决策 13 一致（由 `levels.go` 测试保证）。
- [ ] 运行 `go test ./internal/i18n`，期望通过（新文字都有英文翻译）。
- [ ] 运行 `go vet ./internal/syncfile ./internal/profile ./internal/app ./internal/view/settings`，期望无输出。
- [ ] 运行 `GOOS=windows go build ./...`、`GOOS=linux go build ./...`、`scripts/build-ios.sh`、`scripts/build-core-android.sh`（JDK 17），期望全部编译通过。
- [ ] 在 VM 中可观察：macOS VM 的「设置 › 常规 › 配置同步」出现「迁移数据到 iCloud」；点击后显示分组计划，确认后同步文件夹里出现 `data/manifest.json` 和 `items/*.lfd`。第二个数据目录（第二个实例）开启同步后，横幅提示有待同步项，确认后本地订阅和聚合订阅出现。
- [ ] 在 VM 中可观察：「导出…」生成 `.lanflow` 文件，在另一个数据目录中「导入…」后，冲突对话框可以逐项选择，选「两份都保留」后出现带「（副本）」后缀的订阅。
- [ ] 阶段三：在 VM 中可观察：自动同步模式下，A 修改一个聚合订阅的规格，数秒内 B 跟着变化；手动同步模式下，B 只显示「有待同步的数据」。
