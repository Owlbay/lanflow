# Android 版：系统 VPN 与内核

Lanflow 在 Android 上用系统 VPN（`VpnService`）接管流量，Mihomo 内核作为子进程跑在 VPN 的 TUN 文件描述符上。本文说明结构、构建、验证情况和已知限制。

## 结构

| 位置 | 作用 |
|---|---|
| `internal/platform/tunnel/android/` | MyGo 原生模块：Go 接口 `VPN`（`android.go`），生成的绑定（`android_native.go`、`*.mygo.kt`，勿手改，`mygo native check` 重新生成） |
| `kotlin/.../LanflowVpnService.kt` | `VpnService`：前台服务通知、建立接口、`onRevoke`/`onDestroy` 事件 |
| `kotlin/.../Android.kt` | 给 Go 的入口：`permission`（只查，不弹框）、`prepare`（用户授权）、`ready`（启动前确认，不弹框）、`start` 返回 fd、`stop`、`events`、`nativeLibraryDir`、`apkPath` |
| `kotlin/.../LanflowNotificationAccess.kt` | 通知权限的查询和申请：只在用户点了「开启通知」或设置里「系统通知」的开关时弹框，区分拒绝和划掉（判断在 `internal/platform/perm/notifications.go`） |
| `kotlin/src/main/AndroidManifest.xml` | service 声明（`BIND_VPN_SERVICE`、`foregroundServiceType="specialUse"`）、前台服务权限；合并进 App 的 manifest |
| `kotlin/src/main/jniLibs/arm64-v8a/libmihomo.so` | 内核程序（不入库，`scripts/build-core-android.sh` 生成） |
| `internal/platform/tunnel/tunnel_android.go` | 只在 Android 编译：`init` 里 `tunnel.Register`；实现 `Tunnel`、`core.Runner`、`core.ConfigStager` |
| `internal/platform/tunnel/fdconfig.go` | 把运行配置改写成"在 fd 上跑 TUN"的版本（各平台都编译，桌面可跑单元测试） |
| `mygo.json` 的 `android.minSdk: 29` | 从 APK 内运行程序需要 Android 10+ 的动态链接器 |

### 启动流程

1. 服务层（`internal/app`）照常生成 `runtime.yaml`，调 `Runner.Start(spec)`。
2. Runner 用 `fdConfig` 改写 `spec.Config`，写到 `<workDir>/android-runtime.yaml`：
   - `tun.enable: true`、`tun.file-descriptor: 3`、`tun.stack: gvisor`（见下文）
   - `auto-route`、`auto-detect-interface`、`strict-route` 关掉；删掉 `device`、`include/exclude-interface`、`route-address`、uid/package 过滤、`auto-redirect` 和根上的 `interface-name`——路由和出口网卡归系统 VPN
   - `inet4-address`（默认 `198.18.0.1/30`）、`inet6-address`（默认 `fdfe:dcba:9876::1/126`）、`mtu`（默认 9000）写成显式值，VPN 接口用同样的地址
   - 配置没有启用的 `dns` 时补上与 `profile.compose` 开 TUN 时相同的默认 DNS（fake-ip、doh.pub/alidns）：VPN 给应用的 DNS 服务器只有 TUN 的 `dns-hijack` 会应答，没有内核 DNS 就解析不了域名
3. `VPN.Ready`：确认用户允许过 VPN，没有就报 `core.ErrVPNMissing`，不弹框。授权是启动前的独立一步：用户点连接时服务层经 `VPN.Prepare` 弹系统的 VPN 授权框（`VpnService.prepare`），不计入启动时限。通知权限不在这里申请：首次连接成功后，概览有一行「断线时通知你」，点了才弹（Android 13+）；没有它 VPN 照常运行，只是通知栏不显示。`VpnService.prepare` 会顶掉别的 VPN，所以平时只读 `activate_vpn` 这项 AppOps（`VpnPermission.kt`）。
4. `VPN.Start`：启动前台服务，`Builder` 设地址、`0.0.0.0/0` 与 `::/0`、DNS（TUN 地址的下一个，如 `198.18.0.2`）、`route-exclude-address`（Android 13+ 的 `excludeRoute`）、`addDisallowedApplication(自己)`，`establish()` 后 `detachFd()` 把 fd 交给 Go。
5. Go 用 `exec.Cmd.ExtraFiles` 把 fd 作为 3 号描述符传给内核：`/system/bin/linker64 <apk>!/lib/arm64-v8a/libmihomo.so -d <workDir> -f android-runtime.yaml -ext-ctl-unix <sock>`，随后关掉自己那份 fd——内核退出时接口随之失效，不会把流量吞进黑洞。
6. 服务层照常经控制接口（unix socket，`core.ControllerAddress()`，即 MyGo 设置的 `TMPDIR` = 应用 cache 目录，实测 `/data/user/0/<包名>/cache/lanflow-<uid>.sock`，远短于 `sun_path` 限制，仅本应用可写）等 `GET /version`。

停止：SIGINT，5 秒后 SIGKILL，再停前台服务。用户在系统设置里断开 VPN 或别的 VPN 接管（`onRevoke`）、系统结束服务（`onDestroy`）时，Runner 结束内核并经 `Exited()` 报告原因。"停止"的标记按服务实例记，避免上一个实例迟到的 `onDestroy` 误杀新启动的内核（实测遇到过）。

### 为什么从 APK 内运行内核

Android 10 起应用不能执行数据目录里的文件（W^X），能执行的只有 APK 和原生库目录里的。MyGo 的 Gradle 模板固定 `useLegacyPackaging = false`（合并后 `extractNativeLibs=false`），原生库不解压，`nativeLibraryDir` 是空的。所以内核以 `libmihomo.so` 未压缩地放在 APK 里，用系统动态链接器 `/system/bin/linker64` 按 `base.apk!/lib/arm64-v8a/libmihomo.so` 路径加载运行（与系统加载 APK 内 `.so` 的方式相同；要求内核是 PIE，Android 版 Mihomo 是）。若某天原生库被解压了，`Binary()` 优先用 `nativeLibraryDir` 里的文件直接执行。

### 为什么自己编译内核

官方 `mihomo-android-arm64` 发布版的 TUN 启动时无条件读 `/data/system/packages.xml`（用于包名↔uid 映射），只有 root 能读，普通 App 里报 `build android rules: read packages list: permission denied`，TUN 起不来。`-tags cmfa` 可以绕开，但会打开 embed 模式，禁用 `PUT /configs` 热重载和 system DNS。

所以 `scripts/build-core-android.sh` 从源码编译：
- 源码是 Go 模块 `github.com/metacubex/mihomo@v1.19.36`，`go mod download` 按 sum.golang.org 校验，脚本再比对固定的 `h1:` 值；依赖按 Mihomo 自己的 go.sum 校验
- 只改一处（在源码副本上）：`listener/sing_tun/server_android.go` 的 `buildAndroidRules` 在配置没写 `include-package`/`exclude-package`/`include-android-user` 时直接返回，不读包列表。Lanflow 不用这些字段，分应用由 VpnService 决定。上游这个函数变了脚本会停下
- 构建参数同官方发布版：`-tags with_gvisor -trimpath`，`constant.Version` 写版本号；用 NDK 的 `aarch64-linux-android29-clang`

升级内核时改脚本里的 `PINNED_VERSION`/`PINNED_H1`，并确认补丁仍然适用。

### 为什么排除自己、为什么是 gVisor

内核是应用的子进程，UID 相同。子进程不能调 `VpnService.protect()`（只有持有 `VpnService` 的进程能），所以用 `addDisallowedApplication(packageName)` 让整个应用（含内核）走物理网络，避免回环。代价：

- 应用自身的 Go 网络请求（订阅更新、出口 IP 探测等）不经 VPN；需要经代理的请求要显式走内核的 mixed 端口（现有的探测已经这么做）。
- Mihomo 的 `system` 栈（以及 `mixed` 的 TCP 部分）经内核协议栈回包，被排除 UID 的回包会走物理网卡而不是 TUN，所以强制 `gvisor`。

### 热重载

`vpnRunner` 实现了 `core.ConfigStager`：重载前要把新的 `runtime.yaml` 改写成 `android-runtime.yaml`，否则新配置里没有 `file-descriptor`，内核会关掉 TUN。手机上内核总在系统 VPN 里，与设置里的 TUN 开关无关，所以服务层的 `reloadPath` 在手机上总是经隧道 Runner 的 `StageConfig`（`internal/app/lifecycle.go`，测试 `TestPhoneReloadAlwaysStages`）。手机上的「VPN 开关」即启停内核（StartCore/StopCore），Runner 不看 `settings.TUN`。

新配置要换隧道时（地址、IPv6、`route-exclude-address`，或 `tun` 段里 `fdConfig` 不覆盖的键）不热重载：Mihomo 会关掉 VPN 的描述符，再建不起来。服务层这时重启 VPN（`core.TUNKeeper`），连接会断一次；新配置起不来时退回原来的并撤销改动，见 [phone-ios.md](phone-ios.md)。保存期间用户停止了 VPN 就不再重启。

## 构建

前提：Android SDK（API 36）、**JDK 17**（MyGo 的 Gradle 工程固定 `jvmToolchain(17)`，JDK 21/25 都不行，用 `JAVA_HOME` 指定）、NDK（MyGo 用它的 clang 编 Go，取 `$ANDROID_HOME/ndk/` 下最高版本或 `ANDROID_NDK_HOME`；本机验证用 29.0.14206865）。

```bash
scripts/build-core-android.sh
```

```bash
scripts/prepare-geo.sh android
```

```bash
JAVA_HOME=<JDK 17> go tool mygo build -platform android/arm64
```

`prepare-geo.sh` 把校验过的地理数据库放进 `resources/geo/`，随 APK 打包（约 11 MB，安装后由 MyGo 解压到应用目录，`MYGO_RESOURCES` 指向它）。没有它们时，规则用到 GEOIP/GEOSITE/IP-ASN 的订阅要在首次启动前从 GitHub 下载数据，下载不到内核就启动不了。

三步合在 `scripts/build-android.sh` 里，产物为 `build/android/lanflow-<版本>-android-arm64.apk`，最后用 `apksigner` 打出签名证书。CI 的「Android build」每次用 runner 的调试密钥跑一遍这个脚本，发布时同一个脚本用发布密钥签名。

只检查 Go 代码能否编译时，不用跑完整构建，但要带 cgo 和 NDK 的 clang，否则依赖会报未定义：

```bash
CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC=<NDK>/toolchains/llvm/prebuilt/darwin-x86_64/bin/aarch64-linux-android29-clang go build ./internal/view/...
```

## 发布

发布流程（`.github/workflows/release.yml` 的 Build Android）把 APK 附在 Release 上。手机只接受与已安装版本**同一把密钥**签名的更新，所以所有版本必须用同一把发布密钥：调试密钥每台机器（每个 CI runner）都不一样，用它签的版本以后无法覆盖升级。仓库里没有发布密钥时，Release 照常发出桌面版，只是没有 APK，运行页上有一条警告。

生成发布密钥（只做一次，密钥和密码要离线备份；丢了之后的版本就不能给已安装的用户升级）：

```bash
keytool -genkeypair -keystore lanflow-release.jks -storetype PKCS12 -alias lanflow -keyalg RSA -keysize 4096 -validity 10000
```

```bash
keytool -list -v -keystore lanflow-release.jks -alias lanflow
```

在仓库 Settings › Secrets and variables › Actions 里设置：

| 名称 | 类型 | 内容 |
|---|---|---|
| `ANDROID_KEYSTORE_BASE64` | Secret | `base64 -i lanflow-release.jks` 的输出 |
| `ANDROID_KEYSTORE_PASSWORD` | Secret | 密钥库密码 |
| `ANDROID_KEY_PASSWORD` | Secret | 密钥密码，与密钥库密码相同时不设（PKCS12 两者总是相同） |
| `ANDROID_KEY_ALIAS` | Variable | 别名，不设为 `lanflow` |
| `ANDROID_CERT_SHA256` | Variable | 上面 `keytool -list` 打出的 SHA256 指纹；设了之后，签出来的证书不是它就停止发布 |

本地签名构建：`LANFLOW_ANDROID_KEYSTORE=<jks> MYGO_ANDROID_KEYSTORE_PASSWORD=<密码> scripts/build-android.sh`（只在这次构建里把 `android.keystore` 写进 `mygo.json`，结束后还原）。

`versionCode` 由 MyGo 从版本号算出（主×10000 + 次×100 + 修订，0.1.22 为 122），只要版本号递增，覆盖安装就成立。应用内支持检查并一键下载更新（`设置 › 关于`）：从 GitHub Release 的 `SHA256SUMS.txt` 读取最新 `lanflow-<版本>-android-arm64.apk` 及其校验值，按「VPN 代理 → GitHub 下载镜像 → 直连」回退下载并支持断点续传，校验 SHA-256 及 APK 包名/签名证书一致后，复用 MyGo 内置 `FileProvider` 弹出系统安装界面点击更新（首次需授予「安装未知应用」权限，见「已知限制」），旧版本缓存 APK 在下次启动时自动清理。

调试时 `go tool mygo dev -platform android -device emulator-5554` 装可调试版（包名 `com.lanflow.app.dev`），可以 `adb shell run-as com.lanflow.app.dev cat files/Lanflow/logs/mihomo.log` 看内核日志。

## 验证情况（模拟器 armadra-api36，arm64，Android 16 / API 36）

已验证：
- 第一次点连接弹出系统 VPN 授权框，授权后 `tun0` 建立（`198.18.0.1/30`、`fdfe:dcba:9876::1/126`、DNS `198.18.0.2`、MTU 9000、本应用 UID 被排除），状态栏有钥匙图标
- 内核经 `linker64` 从 APK 内启动，日志 `[TUN] Tun adapter listening at: tun0(fd=3) … ip stack: gVisor`；控制接口 unix socket 有响应，界面显示 "Running · Mihomo v1.19.34"
- 设置里 TUN 关着时更新订阅触发热重载：`reload config: ok`，内核进程不变、TUN 未重建，之后流量仍经节点
- VPN 内应用（`adb shell` 的 UID 2000）`nc example.com 80`：DNS 经 fake-ip 解析，TCP 经内核转到本机测试 HTTP 代理节点，节点记到 `CONNECT example.com:80`，客户端收到 HTTP 响应；直连 IP（`1.1.1.1:80`）同样经节点

未验证：
- 用户在系统设置里断开 VPN / 另一个 VPN 接管时的 `onRevoke` 路径
- 浏览器流量（模拟器 Chrome 首次启动要同意服务条款，未代为同意；改用 shell 的 `nc` 验证）
- 真机、x86_64、Android 10–15

以上是接入时的记录（2026-11-26 提交）。之后界面重做：运行中在概览显示「已连接」，内核版本移到设置 › 内核，手机的设置里不再有 TUN 开关。

## 分应用代理、通知栏统计与电池策略

- **启动行为与统一开关**：
  - 打开应用时**不会自动启动内核**。
  - 导入第一份订阅也不启动，由用户点连接；第一次点连接时弹出系统的 VPN 授权框。
  - 小组件和磁贴点连接时若没有授权，只打开应用，应用到前台后再申请并连接（`LanflowControls.connectOnceOpen` → 命令 `connect`）。60 秒内没到前台就作罢；除了用户取消，没连上时应用都切到概览，由连接卡说明原因。
  - 切换订阅、添加手动节点、保存第一份聚合订阅都不会自动启动内核。
  - 概览的大开关就是系统 VPN，也是内置 Mihomo 内核的启停；设置 › 内核里没有单独的「重启内核」。
- **分应用代理**（`Settings.Android`：`AppProxyMode` / `AppProxyPackages` / `BypassSystemApps`）：入口在设置 › 代理的第一行，手机的「更多」里也有；手机是推入页，平板是对话框。
  - `all`：默认全部应用走 VPN 隧道，仅排除本应用 UID（`addDisallowedApplication(packageName)`）。
  - `allowlist`：白名单模式，仅允许所选包名经 `VpnService.Builder.addAllowedApplication` 进入 VPN；开启 `BypassSystemApps` 时跳过未显式选中的系统应用。
  - `blocklist`：黑名单模式，所选包名连同可选未更新系统应用一起通过 `addDisallowedApplication` 直连。
  - **自动选取与图标展示**：分应用代理页内置常见国内/海外应用规则（`model.AutoSelectAndroidApps`），支持一键「自动绕过国内应用（推荐）」、「自动仅代理海外应用」及模式内「自动选取」，减少手动逐个勾选；原生通过 `PackageManager.getApplicationIcon` 导出 96×96 PNG 图标（`VPN.AppIcon` -> `API.AppIcon`）并在分应用列表行内异步缓存渲染。
  - 通过 `AndroidManifest.xml` 声明 `QUERY_ALL_PACKAGES`，由 `Android.kt` / `LanflowVpnService.kt` 查询已安装应用并同步给应用列表。勾选的应用先记在页面上，点「应用更改」或离开页面时一次保存；VPN 运行中改了模式、包名或「绕过系统应用」会自动重启隧道使其生效。
- **通知栏分流速度统计**（`NotifySpeed` + `tunnel.AndroidHost.UpdateNotification`）：
  - 亮屏期间（省电模式后台除外）保持轻量的 `/traffic` 1Hz 流提供实时总速率（`Up` / `Down`）与 60 秒趋势历史，`/connections` 提供真实代理/直连分流速率（`ProxyUp` / `ProxyDown` / `DirectUp` / `DirectDown`），并在对应方向总速率归零时同步清零；息屏或省电模式后台自动暂停 `/traffic` 以省电；节流后推送至 `LanflowVpnService`。
  - 常驻通知的标题是「节点 · 模式」（直连模式只写模式，还不知道时写「正在连接…」）；「通知栏实时速度」（设置 › 常规）打开时使用 `DecoratedCustomViewStyle` 自定义视图，折叠态显示总上下行摘要与迷你趋势火花线，展开态显示总下载/上传速率、代理/直连两行分流明细及 60 秒上下行双曲线速度趋势图（算法参考主界面速度趋势图：右对齐 60 秒窗口、五点加权平滑、水平切线三次贝塞尔曲线、渐变填充与最新采样点），并跟随系统通知栏深浅色；关闭时没有正文。带两个按钮：「模式：规则」点一次换到下一个模式，「停止」断开 VPN。安卓 14 起常驻通知可以划掉，划掉后到下次启动 VPN 前不再出现。`setOnlyAlertOnce(true)` 防响铃；息屏状态下自动跳过通知刷新。
- **通知渠道与锁屏**：
  - 三个渠道：连接状态（`lanflow.vpn`，常驻通知，低打扰）、连接中断（`lanflow.conn`，高）、订阅与同步（`lanflow.subs`，默认）；旧的 `mygo` 渠道删掉，在系统里关掉或调低过它的，沿用到「连接中断」和「订阅与同步」。在系统里关掉某个渠道后，设置里对应开关写「已在系统中关闭」。
  - 用户在系统里选了锁屏隐藏敏感内容时，锁屏上换成公开版：常驻通知是「VPN 已连接」，事件通知只有固定标题，不带订阅、节点和网络名。没选时照常显示全文，应用不能强制。
  - 通知用事件的键替换和撤回，点通知打开对应页面。
  - VPN 被系统收回时，5 秒内有另一个 VPN 起来才提示已被它接管，否则不提示。
- **电池管理策略**（`BatteryMode` / `WakeLock` / 电池优化豁免）：入口在设置 › 常规，手机的「更多」里也有。
  - 支持 `balanced`（均衡）、`performance`（性能优先）、`powersaver`（省电）三种策略，自适应调整后台连接采样间隔（`connInterval` / `refreshTicksHidden`）与通知刷新节流；`powersaver` 在后台抑制非强制通知更新。
  - 可选 `PARTIAL_WAKE_LOCK`（`WAKE_LOCK` 权限）防止息屏断流，开关时直接作用于运行中的服务，不重启隧道；并支持查询 `PowerManager.isIgnoringBatteryOptimizations` 与调用系统 `ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` 豁免入口。

## 已知限制

- 只打 arm64-v8a。
- 应用自身流量不经 VPN（见上）。
- "始终开启的 VPN"由系统拉起服务时，服务直接退出：内核只由应用启动。
- 按 Wi-Fi 切换订阅在安卓上没有，从别的设备同步来的规则保留但不执行。
- 应用内更新要先允许「安装未知应用」：先弹确认框说明，打开系统设置，返回且已允许后接着安装。安卓 11 打开这项权限时系统可能结束 Lanflow，返回后不会自动继续（按系统源码推断，未在设备上验证）。
