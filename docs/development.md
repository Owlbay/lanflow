# 开发、CI 与发布

面向维护者：本地开发、测试、CI、打包、发布和应用自动更新。用户文档见 [README](../README.md)。

## 本地开发

需要 `go.mod` 中 `go` 指令声明的 Go 版本或更新。先下载官方 Mihomo 与地理数据库到 `bin/`：

```sh
scripts/fetch-core.sh                 # 宿主平台；也可 scripts/fetch-core.sh windows amd64
```

内核版本固定为 `scripts/fetch-core.sh` 中的 `PINNED_VERSION`。脚本按 SHA-256 校验每个文件（内核用脚本内置的官方哈希，地理数据用 GitHub API 给出的 asset digest），不符即退出。内核写到 `bin/<goos>-<goarch>/`，宿主平台另复制一份到 `bin/mihomo`；地理数据写到 `bin/geo/`。网络受限时可设 `GITHUB_MIRROR`，镜像下载的文件同样要通过校验。`MIHOMO_VERSION` 可临时换成其他版本（校验值改向 GitHub API 查询）。

运行（真实服务 / 模拟数据）：

```sh
go tool mygo dev
LANFLOW_FAKE=1 go tool mygo dev
```

Lanflow 分为后台服务进程（`Lanflow --service`）和窗口进程（默认）。窗口进程发现服务没在运行时，会用同一个可执行文件带 `--service` 拉起它；`LANFLOW_SINGLE=1` 以拆分前的单进程方式运行，用于排障。详见 [service-split.md](service-split.md)。

开发版（`go run`、`go build`、`mygo dev`）与正式版共用数据目录和本机接口，所以启动时先看接口由谁提供：是另一份可执行文件（通常就是正在用的正式版）时，提示后退出，不结束它，也不碰它的内核和数据；要用真实服务调试，先退出正式版，并等它的进程和内核都结束。自己上一次留下的服务照常复用或替换。`go run` 每次的可执行文件路径都不同，它留下的后台服务也算另一份，要先从托盘退出；反复调试用 `mygo dev`。

模拟数据（`LANFLOW_FAKE=1`）使用单独的本机接口，可以和正式版同时运行，也可以用来试 ctl：`LANFLOW_FAKE=1 go run ./cmd/lanflow`，另开终端 `LANFLOW_FAKE=1 go run ./cmd/lanflow ctl status`。`LANFLOW_SOCKET` 只换接口地址，不换数据目录：真实服务即使另指定了地址，正式版在运行时也不会启动。开发版不改开机启动项和链接（`lanflow://`、`clash://`）的注册，这两项用打包版测试。

### 测试与检查

```sh
go vet ./... && go tool mygo vet .
CGO_ENABLED=0 go test -shuffle=on ./...
go test -race -shuffle=on ./...       # 需要 cgo（macOS 自带的工具链即可）
go run ./scripts/testparts -part 1/1 -plain lanflow/internal/view -race -shuffle=on   # CI（Linux）的跑法
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
go mod tidy -diff
```

CI 使用的 staticcheck 与 govulncheck 版本固定在 `.github/workflows/ci.yml` 中；本地结果与 CI 不一致时，以那里的版本为准。

`internal/app`、`internal/core`、`internal/capture/agent` 中的端到端测试使用 `bin/mihomo`，`internal/locate`、`internal/profile` 的部分测试使用 `bin/geo/`；没有这些文件时自动跳过，其余测试不需要网络。端到端测试不会改动系统代理；改动真实系统设置的测试需显式开启：

- `LANFLOW_LIVE_SYSPROXY=1 go test -run LiveSystemProxy ./internal/app/`：实测系统代理（只用直连节点，几秒后自动恢复原设置）。
- `scripts/vm-e2e.sh` 在虚拟机里运行 `LANFLOW_LIVE_E2E` 测试；`scripts/vm-tun-test.sh <虚拟机名>` 实测 TUN（安装权限组件、开启 TUN、关闭后路由恢复、卸载无残留）。

`go run ./scripts/landgrid` 用 Natural Earth 数据重新生成出口地图画的陆地轮廓 `internal/geo/land_outline_data.go`。

## 目录

| 目录 | 职责 |
| --- | --- |
| `cmd/lanflow` | 入口：后台服务进程（`--service`）与窗口进程、单进程排障模式、`ctl` / `mcp` / `capture-agent` 子命令 |
| `internal/split`、`internal/autostart` | 两个进程的启动、连接与交接；登录时启动后台服务 |
| `internal/model` | 共享数据类型 |
| `internal/app` | 服务层（`app.API` 的实现）；`app/remote` 为窗口进程使用的远程客户端；`app/fake` 为界面开发用的模拟数据 |
| `internal/core` | Mihomo 进程管理（unix socket / 命名管道控制，无 TCP 端口） |
| `internal/controller` | Mihomo REST / WebSocket 客户端 |
| `internal/profile` | 订阅存储与下载、覆写合并、运行时配置合成 |
| `internal/syncfile` | 配置同步文件 `lanflow.yaml` 的格式、校验与 JSON Schema |
| `internal/capture` | HTTPS 解密：解密子进程（`agent`）、根证书（`ca`）、系统信任（`trust`）、打码（`redact`）、HAR 导出（`har`） |
| `internal/platform/sysproxy`、`sysdns`、`netinfo` | 系统代理、系统 DNS、本机网络信息 |
| `internal/platform/atrust` | 深信服 aTrust 等分隧道 VPN 的检测 |
| `internal/platform/procicon` | 应用图标 |
| `internal/platform/helper`、`cmd/lanflow-helper` | TUN 权限组件（macOS LaunchDaemon / Linux systemd 服务 / Windows 服务） |
| `internal/geo`、`internal/locate` | 节点名识别、Cloudflare trace 实测、中转分析、陆地轮廓数据 |
| `internal/applog` | Lanflow 运行日志与本地错误收集 |
| `internal/i18n` | 界面文案（简体中文为源语言，另有英文、日文和韩文） |
| `internal/netx`、`internal/fsx`、`internal/seqring` | 不走系统代理的 HTTP 客户端、原子写文件、跨进程增量读取用的环形缓冲 |
| `internal/view/...` | 界面：外壳、托盘与各页面 |
| `internal/rpc` | 本机接口（JSON-RPC 服务端、权限分级、审计与撤销）与方法清单 |
| `internal/ctl`、`internal/mcp`、`skills/lanflow` | `lanflow ctl`、`lanflow mcp` 与配套的 Claude skill |
| `scripts/` | 下载内核、准备打包资源与许可证材料、构建应用、虚拟机测试、CI 分份跑测试 |
| `scripts/landgrid` | 生成陆地轮廓 |
| `examples/feedback-worker` | 反馈上报服务的 Cloudflare Worker 示例 |

源码目录和根目录里的例外登记在 `.repo-layout.json`，新增根目录条目时同步改它。全部文档见 [docs/README.md](README.md)。

技术方案见 [architecture.md](architecture.md)、[service-split.md](service-split.md)（后台服务与本机接口）、[capture.md](capture.md)（HTTPS 解密）、[config-sync.md](config-sync.md)、[advanced.md](advanced.md)、[exit-map.md](exit-map.md)、[feedback-api.md](feedback-api.md)。

## CI

`.github/workflows/ci.yml` 在 PR 和推送到 main 时运行，也可以手动触发。每个作业都设了超时。

- **Lint and cross builds**（Linux）：
  - 权限组件版本检查：组件代码或它依赖的模块有改动而 `cmd/lanflow-helper/VERSION` 没变时报错（`scripts/check-helper-version.sh`）。
  - `go mod tidy -diff`。
  - 第三方声明：`THIRD-PARTY-NOTICES.md` 写的 Mihomo 版本与 `fetch-core.sh` 的 `PINNED_VERSION` 一致，并列全了编入应用和权限组件的 Go 模块。
  - `mygo vet`；对 darwin/arm64、windows/amd64、linux/amd64、windows/arm64 执行 `go vet`，对 linux/amd64、windows/arm64 执行 `go build`。
  - staticcheck、govulncheck：都是必过项，有告警即失败。
- **Android build**（Linux）：装好 API 36、NDK 29、JDK 17 后运行 `scripts/build-android.sh`（从源码编译内核并打 arm64 APK，用 runner 的调试密钥签名），保证发布时安卓不会编不过。
- **Test**（macOS、Windows、Linux，各一个作业）：先用 `fetch-core.sh` 下载内核和地理数据（有缓存；仓库变量 `CI_SKIP_CORE=1` 可跳过下载），再由 `scripts/testparts` 跑一遍全部测试（`-part 1/1`），都带 `-shuffle=on`。竞态检测：Linux 除界面测试（`internal/view/...`）外都带 `-race`，界面里用到后台 goroutine 的测试另由「UI concurrency tests (-race)」一步带 `-race` 跑（五个包一次编译、同时运行）；macOS 只对自身有 macOS 或 Linux 专属文件的包带（`-same linux`：其余的包与 Linux 带着跑的是同一份代码），`internal/view/...` 和 `internal/app/...` 不带（它们在 macOS 上要占满机器）；Windows 不带。testparts 从源码里读测试名，新测试自动加入；它先把测试一次编译好，再按处理器个数同时跑若干个测试进程，耗时长的先跑，界面等大包拆成多个进程，最后核对每个测试恰好跑过一次。进程怎么拆按 `scripts/testparts/costs.txt` 估算（带与不带竞态检测各一个秒数）；某个进程明显偏慢时，先看有没有白等或重复做重活的测试，再按 CI 日志改那里。Go 构建缓存（Lint 里还有 staticcheck 的分析状态）跟着 main 走：push 到 main 的运行结束时各存一份新的，所有运行从最新的一份开始，PR 只读不存；旧的由 `cache-cleanup.yml` 在 PR 关闭时删到每种只剩两份。失败时完整的测试输出（含界面测试打印的页面元素位置）作为 `test-output-<系统>` 产物保留 7 天；输出里各进程的 `-test.shuffle <种子>` 可用来在本地复现同样的顺序。

## 打包

```sh
scripts/prepare-resources.sh darwin arm64     # 内核、权限组件、地理数据库、许可证材料 → resources/
scripts/build-app.sh darwin arm64             # build/darwin-arm64/Lanflow.app 与 .dmg
```

平台参数可换成 `darwin amd64`；Windows 安装程序要在 Windows 上（Git Bash）用 `windows amd64` 执行这两步。

要用 `scripts/build-app.sh` 而不是直接 `go tool mygo build`：`prepare-resources.sh` 会把权限组件的版本和它的 SHA-256 写到 `bin/<平台>/app-ldflags`，`build-app.sh` 通过 `MYGO_LDFLAGS` 把它们链接进应用，安装 TUN 权限组件前据此核对。直接构建出的应用没有这层校验，与发布版不一致。

应用图标是底板上的三道立体波浪，有浅色和深色两版。底板手工维护，在 `scripts/icon/plate-light.svg` 和 `plate-dark.svg`；波浪和所有投影由 `scripts/icon/waves.go` 按参数画，调明暗只改那里的参数。改动后运行 `go run ./scripts/icon`，重新生成下面这些文件，与源文件一起提交：

| 文件 | 用在哪里 |
| --- | --- |
| `scripts/icon/icon.svg`、`icon-dark.svg` | 完整的浅色和深色图标，供查看，不要手改 |
| `resources/icon.png` | 1024×1024 浅色版，MyGo 用它生成 `.ico`、Linux 图标 |
| `scripts/icon/out/Assets.car` | macOS 图标，随系统外观切换深浅；由同目录的 `AppIcon.icon` 编译，需要 macOS 和 Xcode 26 以上，没有时这两样都保持原样。提交编译结果，构建时就不要求 Xcode 版本 |
| `scripts/icon/out/ios-light.png`、`ios-dark.png` | iOS 图标的浅色和深色版，`scripts/build-ios.sh` 使用 |
| `scripts/icon/out/android-foreground.png` | 安卓启动器图标的前景层 |
| `…/res/drawable-nodpi/ic_lanflow_logo.png` | 安卓小组件里的标志 |
| `internal/view/applogo/icon-*.png`、`system-*.png` | 应用图标可选的浅色和深色版：前者用在「设置 › 主题配置」和「关于」里，后者交给 Dock 或任务栏 |

菜单栏（托盘）图标是同形的单色扁平波浪，画在 `internal/view/trayart`；安卓的通知和快捷开关图标（`ic_notif_vpn.xml`、`ic_tile_vpn.xml`）用同样的三道波浪，改动时要一起改。

`prepare-resources.sh` 同时生成 `resources/<平台>/licenses/`（由 `scripts/collect-licenses.sh` 完成），随应用一起打包：Mihomo 的 GPL-3.0 许可证全文（`fetch-core.sh` 从 Mihomo 仓库的对应 tag 下载并校验）、指向该版本源代码的说明、地理数据库的来源与署名，以及编入程序的每个 Go 模块的许可证文件（从本机 Go module cache 复制）。清单见 [THIRD-PARTY-NOTICES.md](../THIRD-PARTY-NOTICES.md)。

手机版的内核随各自的隧道构建，只需要地理数据库：`scripts/build-ios.sh` 和 `scripts/build-android.sh` 会调用 `scripts/prepare-geo.sh <ios|android>`，把它们下载校验后放进 `resources/geo/`，并写好来源与署名；离线时用 `SKIP_GEO=1` 沿用 `bin/geo/` 里已有的文件。

没有设置 `MYGO_UPDATER_PRIVATE_KEY` 时，构建只产出应用和安装包，不产出更新包与更新清单（见下文「应用自动更新」）。

## 发布

1. 改版本号，保持一致（发布流程会核对前两处，不一致即失败）：
   - `mygo.json` 的 `version`；
   - `internal/view/settings/page.go` 的 `appVersion` 常量（未打包运行时「关于」里显示的版本）；
   - 权限组件的代码或它的依赖有改动时，另把 `cmd/lanflow-helper/VERSION` 加一（CI 和发布流程都会检查；已安装的权限组件只在版本号不同时才会被替换）。
2. 在 `CHANGELOG.md` 加 `## <版本>` 一节（与改版本号放在同一个提交里），用「新增功能」「优化改进」「问题修复」分类，写给用户看。这一节会签进更新清单、显示在应用内的更新弹窗，并作为 `release-notes.md` 附件（安卓版从这里取）和发布说明的开头；没有这一节发布会失败（`scripts/check-changelog.sh <版本>` 可以本地检查）。
3. 升级内核固定版本时，同步修改 `scripts/fetch-core.sh` 的 `PINNED_VERSION` 与各平台 SHA-256、`internal/app/coredl.go` 的 `pinnedCoreVersion`、`internal/app/coresums.go` 的 SHA-256，以及 `THIRD-PARTY-NOTICES.md` 里的版本号与链接（测试和 CI 会核对）。各平台的 SHA-256 取自 Mihomo 发布页的 asset digest。
4. 提交并推送到 main，等这个提交的 CI 通过。
5. 在这个提交上打同名 tag（`v` 加 `mygo.json` 的版本号）并推送：

   ```sh
   v="v$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' mygo.json)"
   git tag "$v" && git push origin "$v"
   ```

GitHub Actions（`.github/workflows/release.yml`）随后：

- **校验**（validate）：tag 与上述版本号一致；tag 指向的提交在 main 上；更新签名密钥 `MYGO_UPDATER_PRIVATE_KEY` 已配置；权限组件版本检查通过。地理数据库上游只有每天滚动更新的 `latest`，所以在这里只下载一次，各平台的构建作业使用同一份并按 SHA-256 核对；三个文件的 SHA-256 写进 Release 说明和各平台的构建信息。
- **等待 CI**（wait-ci，与构建并行）：该提交要有一次成功的 CI 运行（推送到 main 或在 tag 上手动触发的才算，PR 的不算）；还在运行就等待，最多 45 分钟；没有或失败则终止，可以在 tag 上手动触发 CI 后重跑。vet、竞态检测、staticcheck、govulncheck、交叉编译和完整的单元 / 界面测试都依赖这次 CI 的结果，构建作业里不再重复。
- **构建**（macOS、Windows、Linux）：准备资源后，只对用到真实内核和地理数据的包（`internal/core`、`controller`、`locate`、`profile`、`capture/agent`、`app`）运行测试，确保它们针对将要发布的内核与数据通过；再用 `scripts/build-app.sh` 构建 macOS arm64 / amd64 的 `.dmg`、Windows 安装程序、Linux amd64 / arm64 的 `.deb`、`.rpm` 和安装脚本用的归档（见 [linux.md](linux.md)），以及签名的更新包、增量包和更新清单；最后核对包内的权限组件摘要、地理数据库和许可证材料。
- **构建**（Android）：仓库有发布密钥（`ANDROID_KEYSTORE_BASE64` 等，见 [phone-android.md](phone-android.md#发布)）时，用 `scripts/build-android.sh` 构建并签名 `lanflow-<版本>-android-arm64.apk`，Release 说明里加一段安卓说明；没有密钥时跳过并在运行页给出警告，Release 不带 APK。
- **发布**（需要以上全部通过）：Release 页只放安装包（dmg、exe、apk）、自动更新文件（`.tar.gz`、`.delta`、`update-*.json`）和 `SHA256SUMS.txt`，并为它们生成构建来源证明（attestation）。SBOM（`lanflow-<tag>.spdx.json`）、各二进制的 `go version -m` 构建信息和地理数据库的 SHA-256 作为这次运行的附件 `release-records` 保留 90 天，不上传到 Release。说明开头是按设备和系统列出该下哪个文件的表格，之后是随包组件（Mihomo 版本与源代码、第三方声明链接、地理数据库 SHA-256），再接 GitHub 自动生成的更新列表。最后上传更新清单——清单一上传，已安装的应用就能看到新版本。

带 `-` 的 tag（如 `v1.0.0-beta.1`）发布为预发布版。发布流程不使用 Go 构建缓存，所用 action 固定到 commit SHA，由 Dependabot 更新。安装包目前没有 Apple Developer ID 签名、公证和 Windows 代码签名（macOS 为 ad hoc 签名）。

## 应用自动更新

Lanflow 用 MyGo 的签名更新（`mygo.Updater`）：「设置 › 关于」里的「检查更新」和「下载并重启」，以及每天启动时的一次自动检查（可在同一处关闭）。「下载并重启」会先让后台服务按正常退出流程结束（恢复系统代理与 DNS、停止解密子进程、停止内核并确认端口释放），再启动新版本。

更新源在 `mygo.json` 的 `updates` 块里：

```json
"updates": {
  "publicKey": "<ed25519 公钥>",
  "github": "Owlbay/lanflow"
}
```

- 已安装的应用读取该仓库最新正式 Release（不含草稿和预发布版）里的 `update-<平台>.json`，按其中的地址下载更新包或增量包，并用 `publicKey` 验证签名后才安装。
- 对应的私钥是仓库 secret `MYGO_UPDATER_PRIVATE_KEY`，发布流程用它为更新包和清单签名。私钥**不要**放进仓库，另在密码管理器里留一份：丢了就无法再向已安装的应用推送更新，泄露则任何人都能向用户下发代码。需要重新生成时用 `go tool mygo keygen`，但换了公钥之后，旧版本不会接受新密钥签名的更新。
- 本地构建若要产出更新包，在构建时提供私钥：`MYGO_UPDATER_PRIVATE_KEY="$(cat /path/to/mygo-update.key)" scripts/build-app.sh darwin arm64`。
- 开发构建（`mygo dev`、`go run`）和由包管理器安装的副本不会自更新；去掉 `updates` 块的构建在「关于」里显示「此版本未配置更新源」。
- 更新窗口里的更新说明来自仓库根目录的 `CHANGELOG.md` 中对应版本的小节（如 `## 1.0.0`），每个发布的版本都必须有，写法见「发布」的步骤。

改用自己的服务器、S3/R2 存放更新，以及清单格式、增量更新等细节，见 [MyGo 文档](https://github.com/egoist/mygo/blob/main/docs/updates.md)。
