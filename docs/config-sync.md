# 配置同步：lanflow.yaml

Lanflow 把用户配置收拢成一个带版本号的声明式文件 `lanflow.yaml`，放进一个会被同步的文件夹（iCloud 云盘、OneDrive、坚果云、Dropbox、Syncthing……），多台设备读写同一个文件。订阅链接等密钥默认不进文件，只写成 `keychain:<id>` 引用，值在各台设备的系统钥匙串里；开启「用口令加密链接」后，密钥用同步口令加密写进文件（见下文「用口令加密链接」）。缓存、统计、窗口位置、`runtime.yaml`、界面状态等运行时数据一直留在本机。

代码：格式在 `internal/syncfile`（加密在 `seal.go`），与服务的衔接在 `internal/app/configdoc.go`（文档 ↔ 状态）、`configapply.go`（加载）、`configsync.go`（目录、轮询、写入、冲突）、`configsecrets.go`（钥匙串）、`configseal.go`（同步口令）；界面在 `internal/view/settings/configsync.go` 与 `syncpass.go`。

## 开启

「设置 › 同步 › 配置同步 › 同步位置」：

| 选项 | 文件位置 |
| --- | --- |
| 关闭（默认） | 不写文件；配置只在本机。下方仍可直接「从 iCloud 导入」或「从同步文件导入…」 |
| iCloud 云盘 | macOS：`~/Library/Mobile Documents/com~apple~CloudDocs/Lanflow/lanflow.yaml`（若已签名的 iOS 端先创建了容器目录则兼容 `iCloud~com~lanflow~app/Documents`）；Windows（需安装 iCloud for Windows）：`%USERPROFILE%\iCloudDrive\Lanflow\lanflow.yaml`；iOS（需 iCloud 容器权限）：应用 iCloud 容器 `Documents/lanflow.yaml` |
| 自定义文件夹… | 所选文件夹下的 `lanflow.yaml`；iOS 上通过系统文件选择器选中 `iCloud 云盘/Lanflow` 后会自动持久化安全作用域书签（`sync-bookmark.bin`），重启后仍可读写；Windows / Linux / Android 也可选择任意同步盘目录 |

### 自动同步与手动同步

开启同步后可通过「自动同步」开关控制同步方式（`Settings.Sync.Manual`）：

- **自动同步（默认开启）**：每秒检查一次同步文件夹，本机改动自动写回、外部改动经校验后自动加载（未通过验证的改动先挂起等你确认，见「外部改动的认证与挂起确认」）；同时提供「立即同步」按钮可随时触发一次双向检查。
- **手动同步（关闭自动同步开关）**：停止后台轮询与自动读写，本机有未上传改动时显示「有尚未上传的本机改动」，提供「立即上传」「立即拉取」和「预览差异」按钮按需同步。

### 多平台直接从 iCloud 导入

不开启持续同步时，可在「设置 › 同步 › 配置同步 › 直接导入」一键「从 iCloud 导入」（在已检测到 iCloud 云盘且存在 `lanflow.yaml` 的设备上出现），或通过「从同步文件导入… / 从 iCloud / 文件导入…（Android 为「从文件导入…」）」在任意平台（macOS、Windows、iOS、Android、Linux）选择 iCloud 云盘中的 `lanflow.yaml` 导入。若文件开启了「用口令加密链接」，导入时会自动弹出同步口令输入窗解密订阅链接与节点凭据。

开启时文件夹里还没有 `lanflow.yaml`：写入本机配置。已有文件且与本机配置相同：直接开启。已有**不同**的文件（通常来自另一台设备）：弹窗二选一，不会悄悄覆盖——

- **使用文件中的配置**：按下文「加载」的流程校验并加载，失败则不开启；
- **用本机配置覆盖文件**：原文件先复制到 `<数据目录>/sync-backups/`，再写入本机配置。原文件带 `encryption` 块时加密保留：这个选择只决定用哪份配置，不替所有设备关掉口令加密；本机没有密钥时，本机的链接写成 `keychain:` 引用，解不开的密文原样保留。原文件若是本版本不能改写的（见「加载」里的「不能改写的文件」），这个选择也会被拒绝。

关闭同步只停止读写，文件留在原处。同步方式本身（`Settings.Sync`）是本机项，不写进文件。

`ctl` / MCP 不能开关同步（`SetConfigSync` 为危险级），只能查看状态和加载文件。

## 文件格式

```yaml
# Lanflow configuration (docs/config-sync.md), schema: docs/schema/lanflow.schema.json
format: 1
settings:            # model.Settings 去掉本机项；键名为字段名的小驼峰（mixedPort、dns.enhancedMode…）
  mixedPort: 7890
  mode: rule
  dns:
    takeOver: true
    nameserver: [https://doh.pub/dns-query]
  ...
overrides:           # 覆写列表，按应用顺序
  - id: global
    name: 全局覆写
    enabled: true
    global: true
    text: |
      log-level: warning
  - id: 3fa2c1d0
    name: 远程覆写
    enabled: true
    global: false
    url: https://example.com/override.yaml   # 从链接下载的覆写；text 是上次下载的内容
    text: |
      ...
  - id: 9b7e4c21
    name: 脚本覆写
    enabled: true
    global: false
    type: js           # 省略即 yaml；js 时 text 是覆写脚本（docs/design.md §6.9）
    text: |
      function main(config, profileName) {
        config.mode = "global";
        return config;
      }
customRules:         # 自定义规则，按匹配顺序，位于订阅规则之前；同步时 payload 不改写，写法见 docs/design.md §6.7
  - type: DOMAIN-SUFFIX
    payload: openai.com
    target: 节点选择
proxyChains:         # 链式代理（docs/chain-proxy.md），只有节点和代理组的名称；没有这个键的文件不改动本机的链路
  - id: 5e6f7a8b     # 各设备相同，生成的节点按它命名
    name: 家宽中转
    hops: [香港自动, 东京 VPS]
    enabled: true
manualNodes:         # 手动节点；凭据字段（password、uuid、token、authStr、ssOptsPassword、obfsPassword）存钥匙串引用或密文；没有这个键的文件不改动本机节点
  - id: 7a8b9c0d
    name: 东京 VPS
    type: socks5
    server: 1.2.3.4
    port: 1080
    username: alice
    password: keychain:node-7a8b9c0d-password
subscriptions:       # 带链接的订阅
  - id: a1b2c3d4     # 各设备相同，覆写选择和 Wi-Fi 规则靠它对应
    name: 机场
    url: keychain:sub-a1b2c3d4
    autoUpdateHours: 12
    overrides: [3fa2c1d0]
webdavPassword: keychain:webdav-password   # 设置了 WebDAV 密码时才有
```

开启「用口令加密链接」时，`format` 之后多一个 `encryption` 块，密钥字段改写为密文：

```yaml
format: 1
encryption:
  kdf: argon2id
  time: 3
  memoryKiB: 65536
  threads: 4
  salt: 3q2+7w0rCZ…==          # 16 字节随机盐
  check: enc:v1:…               # 口令校验块
...
subscriptions:
  - id: a1b2c3d4
    url: enc:v1:Lq9c…           # 订阅链接的密文
webdavPassword: enc:v1:Zt3m…
```

- `format` 是文件格式版本。本版本写 1、读 ≤1；读到更高的版本整份拒绝，不会只读一半。
- Lanflow 写出的文件是**规范形式**：同样的配置总得到同样的字节，所有键都写出（缺少的键在读取时取默认值，便于手写或 agent 只写一部分；例外是 `closeWindow`：有它就以它为准，没有时看 `closeToTray`，与之不矛盾就保留本机的选择）。加载后会按规范形式重写，手写的注释不保留。
- 读取时：未知的键记录为警告并忽略（较新版本的设备可能写入本版本不认识的设置）；本机项的键直接忽略；类型错误、重复的键、无效 ID、订阅引用了不存在的覆写等都会拒绝，并给出行号与路径（如「第 12 行（settings.mixedPort）：应为整数」）。
- JSON Schema 由 Go 结构生成，在 [`docs/schema/lanflow.schema.json`](schema/lanflow.schema.json)。`internal/syncfile` 的测试保证它与 `syncfile.Doc` 一致：改动 `model.Settings` 后运行

  ```sh
  UPDATE_SCHEMA=1 go test ./internal/syncfile -run TestSchemaUpToDate
  ```

  编辑器（如 VS Code 的 YAML 插件）可用它补全和校验。

## 同步什么，不同步什么

同步：设置（常规、代理、DNS、嗅探、外部资源、延迟测试、快捷键、Wi-Fi 规则、下载镜像、WebDAV 地址与账号、高级）、覆写列表、自定义规则、手动节点、链式代理、带链接的订阅及其名称、User-Agent、经代理更新、自动更新间隔、超时和覆写选择。

不同步（排除清单即 `syncfile.Excluded`，测试保证其中每一项都对应真实字段）：

| 文件中的路径 | 原因 |
| --- | --- |
| `settings.ui`、`settings.connHiddenColumns` | 界面状态 |
| `settings.openAtLogin` | 开机启动是本机的登录项 |
| `settings.tun` | TUN 依赖本机安装的权限组件 |
| `settings.corePath` | 本机文件路径 |
| `settings.coreVersion` | 本机安装的内核版本 |
| `settings.geo.updatedAt`、`settings.webDAV.lastBackupAt` | 运行记录 |
| `settings.agentGrants` | 本机对 agent 的授权；放进同步文件等于让能写文件的程序给自己授权 |
| `settings.feedback.autoReport` | 「出错时自动上报」是在这台机器上给出的同意，不随文件带到别的设备；上报地址会同步，token 在钥匙串里不同步 |
| `settings.probe` | 检测设置（问哪些在线来源、用哪些名单、是否检测更多服务和记录历史）是在这台机器上做的选择，不随文件带到别的设备 |
| `settings.sync` | 同步方式本身 |
| `settings.advanced.tunDevice`、`tunIncludeInterface`、`tunExcludeInterface`、`interfaceName` | 本机网卡名 |

本地文件订阅、聚合订阅、聚合模板（以及链接订阅已下载内容，设置页默认勾选包含）不在 `lanflow.yaml` 里，可用数据包单独同步或导出，见 `docs/data-bundle.md`。后台不会自动写第一份数据包 manifest：要在某台设备上执行一次「迁移数据到 iCloud / 同步文件夹」，其他设备解锁同步口令后才能直接使用保存的订阅内容。

另外：从本地文件导入的订阅（内容只在本机）、当前使用的订阅（各设备可以不同，Wi-Fi 规则也会切换它）、订阅内容与流量信息、运行时数据都不在文件里。从本地文件导入的订阅自带的旧式订阅覆写也随订阅留在本机。

## 加载（外部变化）

1. **发现**：同步开启时每秒查看一次文件夹（文件大小、修改时间、冲突副本、iCloud 占位文件），变化稳定 1.5 秒后才读取（去抖，避免读到同步程序写了一半的文件）。
2. **识别自己的写入**：每次写入或加载成功的内容都按 SHA-256 记下（`<数据目录>/sync-state.json`，重启后仍有效）。哈希相同的内容——本机刚写的、已加载的——不会再处理。被拒绝的内容不记入：它被「扣留」（见下），本次运行中不反复加载，重启后会再试一次。文件的大小和修改时间没变时不重新读取和计算哈希（修改不足 3 秒的文件每次都读，其余每分钟复读一次）。
3. **解析与规划**：解码（带行号的错误），算出本机加载后的配置：设置取文件中的值，本机项保留本机的；订阅按 ID 新增、修改、删除（正在使用的订阅和本地文件订阅不删）；覆写列表与自定义规则以文件为准。
4. **校验**：端口占用检查，并用新的设置、覆写和规则合成当前订阅的配置，交给 `mihomo -t`。任何一步失败都**不写入任何东西**，配置保持原状。
5. **应用**：写入订阅、覆写和规则，设置按改动分级处理——可热更新的走 PATCH，需要重载的重新生成配置并重载，更换内核或开启 TUN 需要提升权限时重启内核，其余 TUN 开关走热重载；只有覆写或规则变了时重载一次。应用中途失败（磁盘、端口刚被占用、内核拒绝重载）时**回滚**：覆写、规则、订阅记录和设置都恢复到加载前（`restorePlan`、`undoPlanSettings`），「未加载」就意味着本机与之前完全一样；回滚本身也出错时，错误里会说明「可能只加载了一部分」。文件里已去掉的订阅放到最后、其余步骤都成功后才删除（删除会连同已下载的内容一起丢掉，无法撤回）。配置已生效、只有后续一步没完成（如系统代理没跟上）时算加载成功，另发一条提醒。新出现的订阅在后台下载；但数据包里已有该订阅保存的内容（见 `docs/data-bundle.md`）时，解锁同步口令后直接使用那份内容，不立即下载，之后按订阅的自动更新周期更新；本机没有当前订阅时选用第一个下载成功的。
6. **结果**：外部改动在第 3 步之前先判定是否已验证，未验证的挂起（见「外部改动的认证与挂起确认」）。成功时弹出提示并记录「上次加载」；失败时「设置 › 同步 › 配置同步」和概览页显示横幅，给出原因和行号（`ConfigSyncStatus().Error/ErrorLine`），并说明本机暂不写入同步文件夹；同一份内容只提示一次。修正文件后会再次加载。

### 被拒绝的版本：扣留，不覆盖

被拒绝的外部版本原样留在同步文件夹里（`configsync.go` 的 `heldFile`）。只要它还在，本机就**不写同步文件**：用本机配置覆盖它，等于把其他设备回滚到本机的状态。期间本机的配置改动照常在本机生效，只是不写出，等扣留解除后再写。修改同步口令需要改写文件，此时返回 `ErrSyncHeld`。

失败分两类（`configapply.go`）：

- **内容本身有问题**（解码失败、规划阶段的 `docError`：类型错误、无效引用等）：同样的内容永远加载不了，不自动重试，等文件被修正或替换。
- **取决于本机当时的环境**（校验及之后的失败：端口被占、内核版本较旧、超时、磁盘）：按退避重试，1 分钟起每次加倍，最长 1 小时。

扣留在以下情况解除：这个版本加载成功；另一台设备写入了新版本（按新内容重新走加载）；文件被删除；用户做了决定——`ApplyConfigFile` 加载成功、在冲突副本里选「保留此副本」、或关闭同步后重新开启并选择「用本机配置覆盖文件」。

写入前还有一道检查：文件夹里的文件既不是本机写出的、也不是本机加载过的版本（被拒绝的，或上次查看之后才到的）时不覆盖，下一轮先按「加载」处理它。

**不能改写的文件**（`syncfile.Foreign`）：`format` 高于本版本，或用了本版本不认识的加密方式（`encryption.kdf` 不是 `argon2id`、`encryption` 不是映射、密文不是 `enc:v1:` 而是其他 `enc:` 版本）。旧版本若用自己的配置重写这样的文件，会替所有设备关掉加密，或丢掉新格式增加的内容，所以本机永不覆盖它：自动写入不会，选择「用本机配置覆盖文件」或在冲突里「保留此副本」也会被拒绝，并提示先更新本机的 Lanflow（确实要弃用，就先在同步文件夹里手动移走它）。

### 写回

本机改动（设置、订阅、覆写、规则）会在一秒内写回文件；写入前与上次写入或加载的规范文本比较，没有变化就不写。将要覆盖的文件若是本机加载过、但不是本机写出的版本（例如手写的文件，加载后按规范形式重写），先复制到 `sync-backups/`。

### iCloud 未下载的文件

iCloud 可能只留下占位文件 `.lanflow.yaml.icloud`。此时 Lanflow 运行 `brctl download <路径>` 请 iCloud 下载（最多每 15 秒一次），状态显示「正在等待 iCloud 下载文件…」，期间不读也不写；下载完成后按正常流程加载。开启同步时若遇到占位文件，会先请求下载并提示稍后再试。

### 冲突副本

两台设备同时修改时，同步程序会留下副本：iCloud 的 `lanflow 2.yaml`，Dropbox / Google Drive 的 `lanflow (1).yaml`、`lanflow (… conflicted copy …).yaml`，OneDrive 的 `lanflow-<电脑名>.yaml`，Syncthing 的 `lanflow.sync-conflict-….yaml`（含它们的 iCloud 占位文件）。Lanflow 发现后：

- 不自动加载、不自动删除任何一份；
- 弹出通知，并在设置和概览页显示横幅，逐个副本提供「保留当前文件」和「保留此副本」（都需确认）；
- 保留副本：副本按「加载」的流程校验并加载，成功后写成 `lanflow.yaml`，原文件移入 `sync-backups/`；保留当前文件：副本移入 `sync-backups/`。两种情况都不删除文件。

同时修改的另一种结果是「后写的覆盖先写的」：同一时刻本机也有未写出的改动时，先加载外部变化，再按加载后的状态写出，本机那次改动会丢失。

## 外部改动的认证与挂起确认

能写同步文件夹的一方（共享的 iCloud 账号、网盘目录、同机其他程序）可以改 `lanflow.yaml` 的明文部分：设置、含 JS 脚本的覆写、规则、订阅。后台自动加载因此只接受**已验证**的文件；其余外部改动**挂起等你确认**，不会静默生效。

### 口令文件：校验码（MAC）与序号

设了同步口令的文件，`encryption` 块里多两个键（`internal/syncfile/filemac.go`）：

- `seq`：写入序号，每次以新内容写文件时加一；
- `mac`：整份文件（除 `mac` 自身，含 `seq`）规范编码的 HMAC-SHA256，十六进制。密钥由同步密钥经 HKDF-SHA256 派生（`info = lanflow-yaml-mac-v1`），与加密链接的密钥分离；比较用常数时间。

不知道口令的人既改不了任何一个字段，也不能放回旧文件（序号会小于本机记录）。本机按同步文件夹记下已接受的最大序号（`sync-state.json` 的 `Seqs`，只升不降）；写文件时序号取「本机记录」与「当前文件的序号（仅当它在本机密钥下验证通过）」的较大者加一。`format` 仍为 1：旧版本把这两个键当未知键，只给「未知的键，已忽略」警告；旧版本写回的文件会丢掉它们，新版本把这样的文件当作「未验证」。

### 什么样的外部改动算已验证

自动加载（每秒轮询发现的外部改动，以及 `UnlockSync` 之后的重新加载）要求同时满足：有 `encryption` 块且本机密钥能打开它；MAC 通过；`seq` 不小于本机记录。否则挂起，原因码如下：

| 原因（`SyncPending.Reason`） | 情形 |
| --- | --- |
| `unsigned` | 文件没有 `encryption` 块（没设同步口令，或块被删掉） |
| `locked` | 有块，但本机没有能打开它的密钥（还没解锁，或口令已在其他设备上修改） |
| `nomac` | 有块、本机有密钥，但没有 `mac`（旧版本写的、锁定的设备写的，或被剥掉） |
| `badmac` | MAC 不符：内容被改动过 |
| `rollback` | MAC 正确，但 `seq` 小于本机已接受的最大序号：有人放回了旧文件 |

没设口令的文件无法认证（没有共享密钥），所以它的每一次外部改动都要确认一次。要免去这一步，设同步口令即可。

### 挂起时发生什么

- 不加载；沿用「扣留」的保护：本机**不覆盖**这份文件，本机的配置改动照常在本机生效，但暂不写出。数据不会丢。
- 状态为 `pending`（`ConfigSyncStatus().Pending`：`Hash`、`Reason`、`Detail`、`Summary`、`Changed`，不含链接明文）。同一个版本只通知一次（「同步文件有待确认的改动」）。
- 「设置 › 同步 › 配置同步」和概览页各显示一条提示。设置页的提示里有：
  - 「查看差异」：与本机配置的差异（`ApplyConfigFile("", true)`）；
  - 「加载」：`ConfirmSyncFile(Hash)`，加载你刚看过的这个版本；文件在你查看之后又变了就拒绝（`ErrSyncPendingChanged`），请重新查看；
  - 「用本机配置覆盖文件」：`SyncConfigNow(push)`，需二次确认；原文件先备份到 `sync-backups/`，覆盖后挂起解除；
  - 原因为 `locked` 时另有「输入同步口令…」：输入正确的口令后文件会被验证，通过则直接加载。
- 加载时若内核拒绝、端口被占用等，挂起保持，错误在提示里给出；不会进入「扣留后自动重试」（重试时文件还是未验证）。
- 确认和覆盖只能在 Lanflow 窗口里做（`ConfirmSyncFile` 为 `LevelUI`，MCP 与 ctl 都没有）。有挂起时，agent 以非 dry run 加载同步文件本身（`ApplyConfigFile` 的路径为空或指向同步文件）一律被拒绝；agent 加载同步目录里其他 yaml 不另行拦截（加载任意文件本来就要用户按连接确认）。

**本机和文件都改过**时用同一套挂起（原因 `both`）：「立即同步」的双向检查、没有权限的同步文件夹恢复后，以及把正在同步的文件夹再选一次而内容不同时，Lanflow 询问保留哪一份。没选之前后台不加载也不写这个文件：文件又有新版本、正好是本机上次写的那份、暂时不见了，或重启之后都一样（`sync-state.json` 的 `asking`）。关掉对话框后设置页的提示还在，手动同步模式下重启后也会重新显示。选「加载」或「用本机配置覆盖文件」并且做成了才解除，关闭同步也解除。

本机改没改按内容判断：两边一致时本机配置的摘要记在 `agreed`（用 `secret.key` 算的 HMAC，因为内容含密码）。摘要取自加载、比较或写出的那一份配置，之后的改动都算改过；没有记录、密钥读不到，或之后在本机输入过 WebDAV 密码（文件可能带着它）时，也按改过处理。

**没有权限的同步文件夹**：后台只读一次，失败就停，并在 `sync-state.json` 的 `stopped` 记下这个文件夹停过。窗口回到最前时重读一次目录，能读就由后台接着做；在「重新选择…」里选同一个文件夹则当场做。停过的文件夹不走普通的加载和写回，而是两边都比较：

| 停下以来 | 恢复时 |
| --- | --- |
| 都没改 | 接着同步 |
| 只有本机改过 | 写出 |
| 只有文件改过 | 按后台的规则：验证通过才加载，否则挂起 |
| 两边都改过，或不知道本机改没改 | 询问 |

得出上面任何一个结果后才去掉记录。iCloud 还没下载完、文件或同步密钥读不出来、加载被拒绝或写入失败都不算，重启后也接着按这张表判断。手动同步模式下后台不恢复，点「立即同步」时按同样的规则比较（只有文件改过就直接加载，这是你要求的）。

不挂起的情形：你主动做的加载——手动拉取、开启同步时选「使用文件中的配置」、冲突副本里「保留此副本」、导入、窗口里的 `ApplyConfigFile`——本身就是你的决定，照常加载。

### 混合版本与已知限制

- **混合版本**：设了口令的设备全部升级之前，旧版本设备写出的文件没有 `mac`，新版本设备会把它挂起为 `nomac`，每次改动都要确认一次；所有设备升级后就不再出现。不提供「本次会话内自动信任」。
- **以后新增的键**：本版本只认识当前的字段。以后版本加了新键并写进文件后，本版本按规范编码重新计算的 MAC 与文件里的不符，判为 `badmac` 并挂起；需要升级本机，或确认一次。
- **锁定的设备写的文件**：锁定的设备照常写文件，但不带 `mac`（它没有密钥）。该设备解锁后并不会重新签名已写的文件，要等它的下一次配置改动才写出带签名的版本；在此之前，其他设备都把这份文件挂起为 `nomac`。
- **重启后第一份文件就挂起、且没有 `encryption` 块**：本机的加密状态此时还没有初始化，点「用本机配置覆盖文件」写出的是**不加密**的文件（链接仍是 `keychain:` 引用，不是明文）。需要加密时，覆盖后在本机重新设一次同步口令。
- **「没有改动」的未验证文件也会挂起**，摘要写「文件与本机配置一致」。否则只去掉 `encryption` 块、其余不动的文件会让本机静默关掉加密。
- 能读写整个数据目录的本机攻击者不在防御范围内：同步密钥、序号记录都在数据目录里。

### 数据包清单

`data/manifest.json` 同样带 MAC（`mac` 字段，旧版本的 JSON 解码忽略它）。子密钥由数据密钥经 HKDF-SHA256 派生（`info = lanflow-data-manifest-v1`），覆盖清单的规范编码，所有写清单的地方（后台写入、改口令重新封装、关闭口令）都在写之前签名。读取时先校验 MAC，再比较 `generation` 与本机记录，小于本机记录算回滚。

清单未验证（`unsigned` 没有 MAC、`badmac` MAC 不符、`rollback` 代数回退）时：

- 计划照常生成，但**后台不自动应用**，本机的改动也不自动写入；通知一次（「数据包清单未验证」），设置页「订阅数据」下出现「数据包清单未验证」一行，写明原因并提示「查看计划并确认」。篡改清单加入的墓碑因此不会删掉本机数据。
- 你在设置里查看计划并确认（`DataBundleApply`）后照常应用，并且**总是重写并签名清单**，内容反映你的选择：应用的条目照常；你跳过的条目里，墓碑不保留，带内容的条目本机有就写本机版本、没有就不保留。新清单的 `generation = max(本机记录, 清单) + 1`，其他设备据此不会再判为回滚；自动同步随即恢复，各设备不必各自确认。
- 代价：混合版本期间，你跳过的、旧版本设备的合法改动会被本机版本覆盖。
- `Disabled`（停用）标记仍按原样处理：最坏只是停止同步，不丢数据。

### 无钥匙串时的兜底密码文件

没有系统钥匙串的设备（部分 Linux 等）把 WebDAV 密码存成兜底文件。v3 格式（前缀 `lfsec:v3:`）的密钥由每台机器的随机安装密钥参与派生（`<数据目录>/secret.key`，32 字节随机数，权限 0600，首次写 v3 时创建；不进 WebDAV 备份、诊断包和 `.lanflow` 导出），所以单独拿到密码文件不能由公开信息解出。读到旧的 v1（XOR）或 v2 文件时，读出非空值后自动以 v3 重写；缺少 `secret.key` 的 v3 文件读不出，按没有密码处理。POSIX 上读取时发现文件权限含组或其他用户位会改回 0600。能读整个数据目录的攻击者仍可解出。

## 密钥

- macOS 和 Linux 的系统钥匙串里只有一条本机主密钥（键 `local-vault-key`；抓包私钥另由解密进程保管）。下面写「存入钥匙串」的内容，在这两个平台上用主密钥加密后存 `<数据目录>/secrets.json`（0600），键名不变。旧版本的钥匙串条目在第一次用到时逐条移过来：写入并读回核对后才删除旧条目。这个文件不进同步、数据包、备份和诊断。其他平台仍各存各的。步骤见 `internal/app/localsecrets.go`。
- 订阅链接以 `sub-<订阅 ID>` 为键存入系统钥匙串（macOS 登录钥匙串，Windows 凭据管理器，经 MyGo 的 Secrets 模块），文件只写 `keychain:sub-<id>`。本机的 `profiles.json` 仍保留自己的一份链接（与之前一样，权限 0600）。同一次运行中已写入的值不重复写钥匙串。
- 手动节点的凭据字段（`password`、`uuid`、`token`、`authStr`、`ssOptsPassword`、`obfsPassword`）以 `node-<节点 ID>-<字段名>` 为键存入系统钥匙串，文件写 `keychain:node-<id>-<field>`；本机的 `manual-nodes.json` 仍保留一份（权限 0600）。另一台设备缺少钥匙串条目时，节点照常保留但跳过下发给内核（在 `MissingNodeSecrets` 中提示），待重新填写凭据或解锁同步口令后恢复。
- WebDAV 密码本来就在钥匙串（键 `webdav-password`）；设置了密码时文件写 `webdavPassword: keychain:webdav-password`。
- 读文件时，引用只认所在字段的那一种键：订阅链接认 `sub-…`，节点凭据认 `node-…`，WebDAV 密码认 `webdav-password`。别的引用当作本机没有，这样能写同步文件的人读不到也动不了本机的其他密码和主密钥。
- 另一台设备读到本机钥匙串没有的引用时，**不报错**：该订阅照常出现在列表里，标为「需要重新输入链接」（`Subscription.NeedsURL`），更新和自动更新跳过并提示；在「编辑」里填入链接后恢复，链接随后写入本机钥匙串。设置页横幅列出这些订阅；手动节点凭据或 WebDAV 密码缺失也会提示。引用保留在文件里，不会因为本机没有值而被删掉。
- 本机数据文件里的密文（`profiles.json`、`manual-nodes.json`、`settings.json`）解不开时（钥匙串被拒绝、密钥条目丢失），配置同步暂停：不加载也不写入，状态里说明原因；WebDAV 备份和导出同样停用。否则缺了代理认证、链接和凭据的配置会同步到其他设备。解不开的密文原样留在本机，拿到密钥后重启即恢复（`internal/app/vaultlock.go`）。
- 文件里也接受明文 `https://` 链接和手动节点明文凭据（人或 agent 手写时）；加载后密钥存入钥匙串，文件重写为引用。
- 同步开启时删除订阅或手动节点会一并删除它对应的钥匙串条目。

### 为什么不用 iCloud 钥匙串同步（kSecAttrSynchronizable）

评估结论：当前做不到，因此条目不设置该属性，另一台 Mac 上需要重新输入链接。原因：

1. 带 `kSecAttrSynchronizable` 的条目只存在于**数据保护钥匙串**（iCloud 钥匙串），写入需要 `kSecUseDataProtectionKeychain`，而这要求应用以开发者团队身份签名并带 `keychain-access-groups`（或 `application-identifier`）权限，通常还需要描述文件。Lanflow 目前没有团队签名和这些权限，调用会得到 `errSecMissingEntitlement`（-34018）。
2. MyGo 的 Secrets 模块（`internal/darwin/secrets.go`，经 purego 调用 Security.framework）只设置 class / service / account / label / data，没有传入其他属性的接口；要支持需要绕过 MyGo 直接调用 `SecItemAdd`。
3. Windows 凭据管理器没有对应的跨设备同步。

等应用有了 Developer ID 团队签名后，可以在 `app.SecretStore` 之外为链接加一个「同步钥匙串」实现：以 `kSecAttrSynchronizable = true`、`kSecUseDataProtectionKeychain = true` 和团队的访问组写入，读取时用 `kSecAttrSynchronizableAny`。文件格式不需要改。

### 用口令加密链接

供不用 iCloud 钥匙串、或在 Windows 与 Mac 之间同步的用户：订阅链接和 WebDAV 密码用一个**同步口令**加密后写进同步文件，任何一台知道口令的设备都能取回。入口在「设置 › 同步 › 配置同步 › 用口令加密链接」。

**格式**（`internal/syncfile/seal.go`）

- 密钥派生：Argon2id（RFC 9106 推荐的第二组参数：64 MiB、t=3、p=4），32 字节密钥。参数和 16 字节随机盐写在文件头 `encryption` 块。选 Argon2id 而不是 PBKDF2：同步文件放在第三方云盘上，内存困难的 KDF 让离线猜口令每次都要 64 MiB 内存，而不只是 CPU 时间。`golang.org/x/crypto` 原本就在依赖图里（经 `golang.org/x/net`），只是改成直接依赖。
- 每个密钥单独用 AES-256-GCM 加密，写成 `enc:v1:<base64(12 字节 nonce ‖ 密文)>`。附加数据（AAD）是 `lanflow.yaml/v1/` 加字段路径：订阅链接为 `subscriptions.<订阅 ID>.url`（按 ID 而非位置，调整顺序不影响），手动节点凭据为 `manualNodes.<节点 ID>.<字段名>`，WebDAV 密码为 `webdavPassword`。把一段密文挪到别的订阅、节点或别的字段，解密会失败。
- `check` 是用同一密钥加密的固定文本（路径 `encryption.check`）。用它判断口令对不对，也用它发现口令在另一台设备上改过：本机保存的密钥打不开它，就要重新输入。
- 读文件时校验 `encryption` 的参数范围（`time` ≤ 16、`memoryKiB` 8 MiB–1 GiB、`threads` ≤ 16、盐至少 16 字节），防止一份恶意文件让本机耗尽内存；有 `enc:` 值却没有 `encryption` 块、base64 无效等都会带行号拒绝。`format` 仍为 1：旧版本把 `encryption` 当未知键忽略，`enc:` 链接当作格式错误拒绝整份文件，不会误读。
- 写文件时，明文没有变化的密钥沿用原来的密文（nonce 随机，每次重新加密都会得到不同的字节），所以规范形式的比较照常成立，没有改动就不写文件。

**本机存储**：口令本身不保存在任何地方。由口令派生出的密钥和它对应的盐存进本机钥匙串（键 `sync-key`，MyGo 的 Secrets 模块），之后每次启动不用再输入。解出的链接照常写入本机钥匙串（`sub-<id>`），WebDAV 密码写入它原本的位置。

**新设备**：开启同步、选「使用文件中的配置」后，其余配置照常加载；加密的订阅标为「需要重新输入链接」，并立即弹出「输入同步口令」对话框（拉取同步文件时同样会弹出）；取消后，设置页「用口令加密链接」下方的「同步口令」一行提供「输入口令…」，概览页也提示「输入同步口令以解锁订阅链接」。输入正确的口令后（`UnlockSync`），派生密钥存入钥匙串，文件重新加载一次：链接填回订阅并开始下载，WebDAV 密码存好。口令错误时对话框里提示「同步口令不正确」，什么也不改。

**未解锁的设备写文件**：本机拿不到明文的密文原样写回，不会因为本机解不开就把别的设备的链接丢掉；本机新加的订阅在解锁前写成 `keychain:` 引用，解锁后再写成密文。

**修改口令**（`SetSyncPassphrase(新口令)`）：生成新盐，用新密钥重新加密全部密钥，原子写回文件（`writeFileAtomic`）。其他设备读到新文件时，保存的密钥打不开新的 `check`，设置页「同步口令」一行提示「同步口令已在另一台设备上修改」并提供「输入口令…」，在此之前它们已有的链接照常使用。只有已解锁的设备能修改口令。同步文件夹里有被扣留的版本时不能修改或关闭口令（`ErrSyncHeld`）。

**关闭 / 开启**：关闭（`SetSyncPassphrase("")`）时文件改回 `keychain:` 引用、去掉 `encryption` 块，并删除本机的 `sync-key`；开启时把已有的 `keychain:` 引用换成密文。未解锁的设备不能关闭（`ErrSyncLocked`，与修改口令相同）：它没有要写回的链接，关闭会让文件连同 `encryption` 块一起丢掉其他设备的全部密文；先输入同步口令解锁。

**在本机忘记口令**（`ForgetSyncPassphrase`）：删除本机的 `sync-key`。本机已有的链接保留；之后文件里新增或修改的链接需要重新输入口令。

**口令丢失**：密文无法恢复。其余配置照常同步；在一台已解锁的设备（钥匙串里仍有密钥）上关闭加密或设新口令，再在各设备上重新输入链接即可；未解锁的设备做不到这两件事。没有任何已解锁的设备时，需先把同步文件夹里的 `lanflow.yaml` 手动移走，再由一台设备重新写入本机配置。界面在设置和修改口令时都说明了这一点，并要求至少 8 个字符。

**不会出现的地方**：日志、诊断导出和 `ConfigSyncStatus` 里没有链接、口令或密文（`applog.Redact` 另外把 `enc:v1:…` 一律打码；`internal/app/configseal_test.go` 检查这一点）。`ApplyConfigFile` 的差异仍以 `keychain:` 引用显示链接。

## 本机接口与 agent

- `ConfigSyncStatus()`（读）：同步位置、文件路径、状态（`off` / `ok` / `waiting` / `error` / `pending`）、待确认的改动（`Pending`）、数据包清单的验证说明（`Data.Unverified`）、上次加载 / 写入时间、拒绝原因与行号、冲突副本、缺少的钥匙串条目，以及加密状态（`Encrypted`、`Locked`、`PassphraseChanged`、`LockedSecrets`）。`lanflow ctl config sync status`。
- `SetSyncPassphrase(passphrase)`、`UnlockSync(passphrase)`、`ForgetSyncPassphrase()`、`ConfirmSyncFile(hash)` 为「仅窗口」级（`LevelUI`）：口令只在 Lanflow 界面里输入、挂起的改动只能在窗口里确认，agent 既不能设置也不能输入口令，更不能确认。
- `ApplyConfigFile(path, dryRun)`（写，可撤销）：按「加载」的流程加载任意一个 `lanflow.yaml`（`path` 为空表示同步文件），返回改动的部分和差异；`dryRun` 只返回差异。差异是本机 `lanflow.yaml` 的文本，订阅链接只以引用出现。`lanflow ctl config sync apply [文件] [--dry-run]`；MCP 工具 `apply_config_file`。agent（MCP 与 ctl）加载的文件若会改动 agent 不能改的设置（内核来源、下载镜像、WebDAV、反馈服务等，同 `PatchSettings` 的禁改清单）则被拒绝，dry run 不受限；MCP 和不在终端里运行的 ctl 只能加载同步目录里的文件。同步文件与冲突副本超过 8 MiB、`data/` 里的文件超过 64 MiB 时不读取。
- `SetConfigSync`、`ResolveConfigConflict` 为危险级：MCP 不提供，ctl 每次都要在 Lanflow 里确认。
- agent 可以直接编辑同步文件夹里的 `lanflow.yaml`；设了同步口令时，agent 写的文件没有有效的 `mac`，Lanflow 会把它挂起等你确认，不会自动加载；校验不通过的则保持原状并在 `config_sync_status` 里给出行号（见 `skills/lanflow/SKILL.md`）。能写同步文件夹的程序因此改不了已设口令设备上的配置，但能让它挂起、打扰你；`agentGrants` 等本机授权不在文件里。

## 导出、导入与 WebDAV 备份

- 「导出…」写出 `lanflow.yaml` 格式（不含本机项）；勾选「包含订阅链接与手动节点」时订阅链接与手动节点凭据以明文写出（文件要拿到别的设备导入），否则不含订阅和手动节点。
- 「导入…」读 `lanflow.yaml`，也读旧版本导出的 JSON；两者都按原有的合并方式导入（设置覆盖、覆写与规则追加去重、手动节点与链式代理按名称跳过已有的、订阅按链接新增），本机项（TUN、内核路径、agent 授权等）保持不变。文件中的 `keychain:` 引用在本机钥匙串中找得到就用，找不到链接的订阅或缺少凭据的手动节点在导入结果中列出。
- WebDAV 备份上传 `lanflow-backup-<时间>.yaml`（含订阅链接与手动节点）；`.json` 的旧备份仍会列出并可恢复。
- **WebDAV 地址需在本机确认**（`internal/app/backup.go`）：地址、账号和备份计划随同步文件与导入的文件走，密码留在本机（或以密文带来）。能写同步文件的人因此可以把地址指向自己的服务器并打开自动备份，让本机把密码和带全部订阅链接的备份发过去。所以密码与服务器绑定：本机记下用户最后确认的 `scheme://host[:port]`（`<数据目录>/webdav.origin`）。在本机保存地址、输入密码，或手动执行测试连接、备份、列出、恢复、删除，都算确认；从同步文件或导入的文件里解出的密码只存进本机，不算确认（密文只绑字段、不绑地址，可以和别的地址一起重放）。测试连接和列出备份会用本机密码登录并确认地址，所以对 agent 是 danger 级（MCP 不开放，ctl 每次确认）。设置里的地址指向另一台服务器（经同步或导入变更）时，自动备份暂停，发一次提醒，`WebDAVInfo.LastError` 说明原因；在「设置 › 同步 › 备份与同步」确认地址后点一次「测试连接」或「立即备份」即恢复。升级前已有的地址在第一次检查时视为已确认。
- **远端目录不能含 `.` 或 `..`**（`internal/app/webdav.go`）：保存设置（包括经同步或导入带来的设置）时拒绝这样的「目录」，请求前也会再检查一次，备份、列出和清理都不会落到配置路径以外。
- **公网 `http://` 被拒绝**（`internal/app/webdav.go`）：`http://` 下密码以明文发送，只允许本机或局域网内的服务器——回环、私有、链路本地和 100.64.0.0/10 地址，不带点的主机名，以及 `.local`、`.lan`、`.home`、`.internal`、`.home.arpa`、`.localhost`、`.ts.net` 结尾的名称；其余须用 `https://`。

## 手动验证（iCloud）

自动测试用临时目录模拟 iCloud 云盘、占位文件和冲突副本（`internal/app/configsync_test.go`），没有在真机或虚拟机上开启 iCloud 同步。真机验证步骤：

1. 两台登录同一 Apple ID、打开 iCloud 云盘的 Mac，A 上「同步位置」选 iCloud 云盘，确认 `~/Library/Mobile Documents/com~apple~CloudDocs/Lanflow/lanflow.yaml` 生成，订阅链接为 `keychain:` 引用。
2. B 上选 iCloud 云盘，应弹出二选一；选「使用文件中的配置」，订阅出现并标为「需要重新输入链接」，设置与 A 一致，TUN 开关不受影响。
3. A 上改代理端口：数秒内 B 的端口随之改变、内核重载；在 B 上改模式，A 跟随。
4. 用文本编辑器把某个设置改成非法值保存：设置页与概览页出现带行号的横幅，配置不变；改回后横幅消失。
5. 在 B 的访达里对 `lanflow.yaml`「移除下载」，看到「正在等待 iCloud 下载文件…」，随后自动恢复。
6. 断开 B 的网络，两边各改一项后恢复网络，等待出现 `lanflow 2.yaml`，横幅提供两个选择，所选结果生效、另一份进入 `sync-backups/`。
