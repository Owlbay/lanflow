# 数据包同步：订阅数据与 .lanflow 导出

`lanflow.yaml`（见 `docs/config-sync.md`）同步不到的那部分数据——本地文件订阅、聚合订阅、聚合模板，以及可选的链接订阅已下载内容——放在数据包里：迁移到同步文件夹的 `data/` 目录，或导出成单个 `.lanflow` 文件。`lanflow.yaml` 的格式不变（`format` 仍为 1），旧版本完全看不到 `data/`。

代码：纯函数在 `internal/syncfile`（`databundle.go`、`dataplan.go`、`lanflowpack.go`），本机数据项的读写在 `internal/profile/bundle.go`，服务接口在 `internal/app/databundle.go` 与 `lanflowpack.go`。

## 不同步什么

不进数据包：流量信息、更新时间、当前使用的订阅、统计、缓存、窗口状态；覆写（已在 `lanflow.yaml` 的 `overrides:` 里，只有本地订阅自带的旧式覆写随订阅项走）。聚合订阅只带 spec 和元数据，生成的内容由各设备按 spec 重新生成。

## 目录格式

```
<同步文件夹>/
  lanflow.yaml
  data/
    manifest.json            # 最后写，明文 JSON，不含名称、链接或节点信息
    items/<kind>-<id>.lfd    # 每项一个加密文件
```

| kind | id | 内容 |
| --- | --- | --- |
| `local` | 订阅 ID | 本地文件订阅的元数据、内容和旧式覆写；`FilePath` 置空（在其他设备上仍显示为「本地文件」订阅，没有原文件路径） |
| `aggregate` | 订阅 ID | 聚合订阅的元数据和 `AggregateSpec` |
| `template` | 模板 ID | 一个聚合模板 |
| `content` | 订阅 ID | 链接订阅已下载的内容；仅当 manifest 的 `options.includeContent` 为真时才有。设置页的「包含链接订阅的已下载内容」默认勾选；手机的「数据包」页也有同一个开关，同样默认勾选。后台持续同步只在已有 manifest 时工作，并沿用它的 `options.includeContent`；**后台不会自动写第一份 manifest**，要在某台设备上执行一次「迁移数据到 iCloud / 同步文件夹」（写入前会列出计划，由用户确认）（已写着 `false` 的不会被自动改成 `true`，需在设置页勾选后再迁移一次）。

新设备开启同步并解锁同步口令后（前提是已有某台设备执行过迁移、同步文件夹里有 manifest），从配置同步来的新链接订阅如果在 manifest 里有 `content` 项，就不立即下载，而是等数据包把内容写入后直接使用：订阅的更新时间取该项的 `modifiedAt`，之后按订阅自己的自动更新周期再更新（保存的内容没过期就不下载）。解锁后 10 分钟仍没写入（冲突待选、文件未从 iCloud 下载完、同步出错）才照旧下载；手动点「更新」不受影响。manifest 里没有该订阅的 `content` 时也照旧立即下载。 |

manifest 只记录 `format`（`lanflow-data`）、`v`（1）、`generation`、`keyCheck`、`options`、`writtenAt`、`device`（仅展示）和每项的 `kind`、`id`、`fileSha256`、`mac`、`size`、`modifiedAt`，以及整份 manifest 的 `mac`。删除用墓碑（`deleted: true`）表示，保留 30 天。manifest 是提交点：读取方只信任 `fileSha256` 与文件一致的项。

本地文件订阅项附带的覆写（`legacyOverride`，可以是 JavaScript 脚本）会在计划里标出（「附带 JavaScript 脚本覆写」或「附带 YAML 覆写」）。应用后按「保存覆写」的同样规则校验（语法，以及组合配置后的 `mihomo -t`）：不通过的覆写保留但停用，结果的错误列表里说明。.lanflow 导入和数据包同步都是如此。

manifest 另带 `mac`：用数据密钥经 HKDF（info `lanflow-data-manifest-v1`）派生的子密钥，对去掉 `mac` 的规范编码做 HMAC-SHA256。缺少 `mac`、`mac` 不符，或 `generation` 小于本机记录时，后台不自动应用，只提示一次；用户查看计划并确认后，本机重写并签名 manifest（跳过的墓碑不保留，跳过的旧条目由本机版本取代），写入的 `generation` 为本机记录与 manifest 中较大者加一。详见 `docs/config-sync.md`「外部改动的认证与挂起确认」与 `specs/sync-integrity/spec.md`。

本机三方比较的基准存在 `<数据目录>/data-sync-state.json`，不上云。

## 加密

- 每个 `.lfd` 文件：`LFD1` 魔数、12 字节随机 nonce、AES-256-GCM 密文；AAD 为 `lanflow-data/v1/<kind>/<id>`，密文挪到别的项就解不开。
- 数据密钥由同步口令派生的 `syncKey` 经 HKDF-SHA256 得到（`info=lanflow-data-v1`），与 `lanflow.yaml` 字段加密用的密钥分开。因此**必须先设置并解锁同步口令**才能使用数据包，否则返回 `ErrDataNeedsPassphrase`。
- `mac` 是 HMAC 而不是明文哈希，云端看不出内容是否相同。
- 改同步口令：`data/` 下全部文件用新密钥重新封装并重写 manifest；仍持有旧密钥的设备读到 `keyCheck` 不符，得到 `ErrDataKeyMismatch`。关闭同步口令：数据包停用（manifest 标记 `disabled`，文件保留，由用户手动清除）。
- `.lanflow` 导出包不使用数据密钥，以便在没有同步口令的设备上导入：数据项以明文 JSON 放进 zip，整个 zip 再用导出口令加密（`SealBackupEnvelope`）。口令留空即明文导出，界面会二次确认。

## 冲突与确认

迁移、导入和持续同步都是：计划 → 用户确认 → 应用。**确认之前不写任何东西。**

1. 计划：`DataBundlePlan`（同步文件夹）或 `ImportLanflowPackPlan`（`.lanflow`）按本机、远端、基准三方比较，逐项给出状态：`same`、`localOnly`、`remoteOnly`、`localChanged`、`remoteChanged`、`conflict`、`localDeleted`、`remoteDeleted`、`kindMismatch`、`tooLarge`、`incomplete`。`.lanflow` 没有基准，两边都有且不同就是冲突。
2. 界面分组为冲突 / 将上传 / 将下载 / 将删除 / 已一致 / 有问题。每项的选择：保留本机（`keepLocal`）、使用云端（`useRemote`）、两份都保留（`keepBoth`，云端那份以「（副本）」后缀和新 ID 存入本机）、跳过（`skip`）。冲突项默认 `skip`；`kindMismatch` 只能选 `keepBoth` 或 `skip`。不做自动合并。
3. 应用：`DataBundleApply` / `ImportLanflowPackApply`，带上计划的 `planID`（10 分钟过期）。应用前重新取快照，两侧在计划之后有变化就返回 `ErrDataPlanStale`，需重新生成计划。然后：把会被覆盖的远端文件和本机项备份到 `<数据目录>/sync-backups/<时间>/`；本机侧逐项应用，失败则回滚；写 `.lfd`（临时文件加 rename）；最后写 manifest，`generation` 加一；回读校验；更新基准。
4. 单项上限 20 MiB，总量上限 200 MiB，超出的项不写入并在计划里标为 `tooLarge`。iCloud 占位文件或上传不完整的文件标为 `incomplete`（`ErrDataIncomplete`），不会据此做决定。`data/` 的版本号高于本版本时返回 `ErrDataForeign`。

## 接口与权限

| 方法 | 级别 | 作用 |
| --- | --- | --- |
| `DataBundlePlan(includeContent)` | 只读 | 生成迁移 / 同步计划，不写任何东西 |
| `DataBundleApply(planID, choices)` | 危险 | 应用计划 |
| `ExportLanflowPack(path, passphrase, includeSecrets)` | 界面（需口令输入） | 导出 `.lanflow` |
| `ImportLanflowPackPlan(path, passphrase)` | 界面 | 解包并与本机比较 |
| `ImportLanflowPackApply(planID, choices)` | 危险 | 应用导入 |

agent（MCP / `lanflow ctl`）只能调用 `DataBundlePlan` 查看计划；会写同步文件夹或本机数据的操作不开放，要用户在界面里确认。

## 平台差异

| 平台 | 迁移目标 | 导出 / 导入 |
| --- | --- | --- |
| macOS | iCloud 或自定义文件夹；占位文件逐个 `brctl download` | 保存 / 打开对话框 |
| iOS | iCloud 容器或书签授权的文件夹；经 `NSFileCoordinator` 读写，只在前台执行 | 系统文件导出 / 选择 |
| Windows | iCloud for Windows 或自定义文件夹；Files On-Demand，读取 30 秒未完成记为 `incomplete` | 保存 / 打开对话框 |
| Android | 自定义文件夹，不显示 iCloud；SAF 桥接未就绪前只支持 `.lanflow` | `ACTION_CREATE_DOCUMENT` / `OPEN_DOCUMENT` |
| Linux | 自定义文件夹，不显示 iCloud | 保存 / 打开对话框 |

## 手动验证

在 Parallels VM 中进行，不要在宿主机启动 Lanflow。

1. 设置同步口令并解锁；导入一个本地文件订阅，搭一个聚合订阅。
2. 「设置 › 同步 › 配置同步」点「迁移数据到 iCloud」：应显示分组计划；确认后同步文件夹出现 `data/manifest.json` 和 `items/*.lfd`，`manifest.json` 里看不到订阅名称或链接。
3. 用第二个数据目录（第二个实例）开启同步：应提示有待同步项；确认后本地订阅和聚合订阅出现且内容一致。
4. 两边各改同一项：应显示为冲突，默认不写；选「两份都保留」后出现带「（副本）」后缀的订阅；`sync-backups/` 里有备份。
5. 「导出…」生成 `.lanflow`（带口令），在另一个数据目录「导入…」：口令错误应报错；正确后冲突对话框可逐项选择。
6. 旧版本视角：只读 `lanflow.yaml`，内容与迁移前一致。
