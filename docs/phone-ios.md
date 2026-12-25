# iOS 版：系统 VPN 与包隧道扩展

iOS 上 App 接管流量的唯一途径是系统 VPN（NetworkExtension 的包隧道），而且 iOS 不允许启动子进程。所以 Lanflow 的 iOS 版这样组成：

```
Lanflow.app                       主 App（MyGo 构建）：界面 + 服务层
├── Lanflow                       Go（含 internal/platform/tunnel/iosvpn）+ MyGo 宿主 Swift
│                                 + 插件 lanflowtunnel（NETunnelProviderManager）
└── PlugIns/PacketTunnel.appex    包隧道扩展（scripts/build-ios.sh 构建）
    └── PacketTunnel              Swift（NEPacketTunnelProvider）+ Mihomo（Go c-archive）
```

## 运行方式

| 环节 | 位置 | 做什么 |
| --- | --- | --- |
| `tunnel.Tunnel` | `internal/platform/tunnel/tunnel_ios.go` | iOS 构建时 `init` 里注册；`Binary` 为 `tunnel.BuiltinBinary`，`Version` 为内置版本 `iosvpn.CoreVersion` |
| Runner | `internal/platform/tunnel/iosvpn/vpn_ios.go` | `Start`：把配置交给扩展，经插件 `startVPNTunnel`；`Stop`：`stopVPNTunnel` 并等系统报告断开；系统报告断开而非 `Stop` 时经 `Exited` 报告（附 `fetchLastDisconnectError` 的原因和内核日志末尾）。同时实现 `core.ConfigStager`（热重载）和 `core.Adopter`（App 重开时 VPN 仍在运行） |
| 插件 | `internal/platform/tunnel/iosvpn/ios/LanflowTunnelPlugin.swift` | 方法 `start` / `stop` / `status` / `message`，事件 `status`；首次 `start` 时保存 VPN 配置，系统随之请求用户允许 |
| 扩展 | `mobile/ios/PacketTunnel/PacketTunnelProvider.swift` | 设置隧道网络（地址、全部路由、TUN 内的 DNS、IPv6 视配置而定），拿到 utun 描述符后启动内核；处理 App 消息 `stage` / `memory` / `version` |
| 内核 | `mobile/ios/tunnelcore`（独立 Go 模块） | Mihomo v1.19.36 以库方式运行；`-buildmode=c-archive` 链进扩展 |

### App Group 里的文件

扩展读不到主 App 的沙盒，两者经 App Group 容器（`group.com.lanflow.app`，两边 Info.plist 的 `LanflowAppGroup`）交接：

```
<group>/core/          Mihomo 的 home（-d）
  source.yaml          主 App 交来的运行时配置（其中指向主 App 内核目录的绝对路径已改到此目录）
  config.yaml          扩展据 source.yaml 生成、内核实际运行的配置
  geoip.metadb 等      从主 App 内核目录复制的地理数据（没有或比那边旧才复制，内核自己更新过的不会被换回旧的）
  mihomo.log           内核日志（超过 2 MB 轮转一份）
<group>/c.sock         控制接口的 unix socket，主 App 的 controller 客户端照常连接
```

真机上容器路径形如 `/private/var/mobile/Containers/Shared/AppGroup/<UUID>`，socket 路径约 90 字节，在 unix socket 的 104 字节上限内（超长时 `Start` 直接报错）。模拟器的容器路径更长，但模拟器本来就不运行包隧道。

### 为什么由扩展生成 config.yaml

TUN 的文件描述符只有扩展知道，而控制接口的 `PUT /configs` 会按所载文件重新应用 `tun` 段——一份没有描述符的配置会让 TUN 掉线。所以每次启动和热重载前，配置都经扩展（`stage` 包）覆盖这些项再交给内核：

- `tun`：`enable`、`stack: mixed`（TCP 走 system 栈、UDP 走 gVisor，比纯 gVisor 省内存）、`file-descriptor`、`mtu: 1500`、`dns-hijack: [any:53, tcp://any:53]`；`auto-route`、`auto-redirect`、`auto-detect-interface`、`strict-route` 关闭（路由和 DNS 由 NetworkExtension 设置，扩展自身的连接本来就不经过隧道）；去掉 `device`。
- 控制接口只留 `external-controller-unix`；去掉 TCP/TLS 控制端口和 `external-ui`。
- `find-process-mode: off`、去掉 `interface-name` / `routing-mark`。
- `geodata-loader: memconservative`、`geo-auto-update: false`。

TUN 的 IPv4 地址由 Mihomo 按 `dns.fake-ip-range` 的首地址取 /30（默认 `198.18.0.1`），扩展据此设置隧道网络；DNS 服务器设为下一个地址，由 dns-hijack 应答。

热重载流程：服务层调用 `ConfigStager.StageConfig` → 主 App 重写 `source.yaml` → `sendProviderMessage({"op":"stage"})` → 扩展生成 `config.yaml` 并回复其路径 → 服务层 `PUT /configs` 该路径（在 Mihomo home 内，通过 `IsSafePath`）。

### 配置校验

`Validate`（代替 `mihomo -t`）在主 App 里只检查配置是一个 YAML 映射：主 App 不链接 Mihomo（否则主 App 多出几十 MB），在扩展里另做一次完整解析又会让内存峰值翻倍。完整校验由 Mihomo 加载时完成：启动失败时 VPN 断开并带原因，热重载失败时 `PUT /configs` 返回 400，服务层保留原配置。

## 内存

包隧道扩展的内存上限约 50 MB（超出即被系统结束）。已采取的措施：

- `debug.SetMemoryLimit(32 MB)` + `GOGC=50`；
- Mihomo 构建标签 `with_low_memory`（小缓冲区），去掉 Tailscale / ZeroTier / EasyTier 出站（`no_*`，它们自带的用户态网络栈单独就会超限）；
- `geodata-loader: memconservative`，不在扩展里更新地理数据；MMDB 以 mmap 读取，干净的文件页不计入占用；
- MTU 1500（gVisor / system 栈的每个包缓冲按 MTU 分配）。

估计：Go 堆空闲约 10–15 MB，规则较多（几万条域名规则）时 20–30 MB；加上可执行文件的脏页、Swift 与 NetworkExtension 约 5–8 MB。中小规模订阅应在上限内；超大规则集、GeoSite 规则（`.dat` 加载开销大）和大量并发连接是主要风险。可执行文件约 40 MB（其中 `__noptrbss` 的 32 MB 是 Go 标准库 FIPS 140 熵源的暂存区，只在 FIPS 模式下使用，零填充页不占内存）。

真机上可用扩展的 `memory` 消息或 Mihomo 控制接口的 `GET /memory` 查看实际占用，Xcode 的 Debug Navigator / Instruments 可看扩展进程的 footprint。

## 构建

```bash
scripts/build-ios.sh simulator
```

先 `go tool mygo build -platform ios/simulator`，再编译 tunnelcore（`GOOS=ios`、c-archive）、编译并链接扩展、放进 `Lanflow.app/PlugIns/`、重编 `Assets.car`（应用图标和启动画面的浅、深两种底色；直接用 `mygo build` 打的包没有这两种底色）、先签扩展再签外层 App（模拟器为 ad hoc 签名，权限像 MyGo 对主 App 那样以 `__TEXT,__entitlements` 段写进可执行文件）。**模拟器不支持包隧道**：模拟器构建只用来检查编译和包结构，VPN 启动会失败。

```bash
LANFLOW_IOS_EXT_PROFILE=/path/to/PacketTunnel.mobileprovision scripts/build-ios.sh device
```

真机构建：MyGo 用主 App 的描述文件签出 `.ipa`，脚本解开后放入扩展，用扩展的描述文件签扩展，再用同一身份重签外层 App，重新打包 `.ipa`。重签外层 App 时改写 MyGo 照搬自描述文件的几项权限（描述文件列出全部可选值，App Store Connect 只收 App 实际用到的）：

- Network Extension 收窄为 `packet-tunnel-provider`；
- `mygo.json` 的 `ios.infoPlist.NSUbiquitousContainers` 声明了 iCloud 容器时，先检查描述文件里有这些容器（没有就报错），再把 `icloud-container-environment` 定为单个值（开发描述文件为 `Development`，其余为 `Production`），把 `icloud-services` 定为 `CloudDocuments`，并去掉 App 不用的 `ubiquity-kvstore-identifier` 和 `icloud-container-development-container-identifiers`。

检查签名：

```bash
codesign -dv --entitlements - build/ios-simulator/Lanflow.app/PlugIns/PacketTunnel.appex
```

```bash
codesign -dv --entitlements - build/ios-simulator/Lanflow.app
```

### 真机需要的准备（开发者账号）

包隧道需要付费的 Apple Developer Program 账号。在 developer.apple.com 上：

1. 建 App Group `group.com.lanflow.app` 和 iCloud 容器 `iCloud.com.lanflow.app`。
2. App ID `com.lanflow.app`：打开 Network Extensions、App Groups（选上面的组）、iCloud（选 iCloud Documents，容器选上面的容器；iCloud 同步与数据包迁移要用）和 Access Wi-Fi Information（按 Wi-Fi 切换订阅要用，权限 `com.apple.developer.networking.wifi-info`）。
3. App ID `com.lanflow.app.PacketTunnel`：打开 Network Extensions 与 App Groups，不需要 iCloud 和 Access Wi-Fi Information。
4. 证书：开发用 Apple Development，TestFlight / App Store 用 Apple Distribution，装进钥匙串。为两个 App ID 各做一个描述文件（开发用选 Development 并勾选测试设备；TestFlight 与上架都用 App Store），下载安装（双击，或放进 `~/Library/Developer/Xcode/UserData/Provisioning Profiles`）。改了 App ID 的功能后，描述文件要重新生成。
5. 在 `mygo.json` 的 `ios` 一节填 `team`（以及需要时的 `provisioningProfile`、`distribution`），然后用 `LANFLOW_IOS_EXT_PROFILE` 指向扩展的描述文件运行 `scripts/build-ios.sh device`。
6. 用 Xcode 的 Devices 窗口或 `xcrun devicectl device install app` 安装 `.ipa`，首次连接时系统会请求允许添加 VPN 配置。

### 上传到 TestFlight

TestFlight 用的就是 App Store 包（`ios.distribution` 默认的 `app-store`），由 `go tool mygo publish` 经 `xcrun altool` 上传到 App Store Connect：

1. 在 App Store Connect 新建 App，套装 ID 选 `com.lanflow.app`。
2. 在「用户和访问 › 集成」建一个 App Store Connect API 密钥，下载 `.p8`（只能下载一次），记下密钥 ID 和 Issuer ID。
3. `mygo.json` 的 `ios.buildNumber`：同一个 `version` 每次上传都要比上次大（不填时等于 `version`，只能传一次）。扩展的 build 号由脚本取同一个值。
4. 用 App Store 描述文件出包（见上一节的 `scripts/build-ios.sh device`），再上传：

```bash
MYGO_ASC_KEY_ID=<密钥 ID> MYGO_ASC_ISSUER_ID=<Issuer ID> MYGO_ASC_KEY=/path/to/AuthKey_<密钥 ID>.p8 go tool mygo publish -platform ios
```

`publish` 默认上传 `build/ios-arm64/<slug>-<version>.ipa`，脚本重新打包的正是这个文件。App Store Connect 处理完（通常十几分钟到半小时）后，构建版本出现在 TestFlight：内部测试员（团队成员，最多 100 人）不用审核；外部测试要先过 Beta 版 App 审核。

上传前留意：

- MyGo 在 Info.plist 里默认写 `ITSAppUsesNonExemptEncryption = false`（不含非豁免加密）。这是出口合规声明，是否成立需要自己判断，不成立时在 `ios.infoPlist` 里改写。
- 审核规则要求 VPN 类 App 由以组织身份注册的开发者账号提交，外部测试的审核同样适用；中国大陆的商店不提供 VPN 类 App。
- MyGo 只为主 App 生成隐私清单；扩展里的 Go 代码同样调用 `stat` 等需要说明理由的 API。若 App Store Connect 来信提示缺少 API 声明（ITMS-91053），再给扩展补 `PrivacyInfo.xcprivacy`。
- 许可证问题见下面「已知限制」。

## 已知限制

- **许可证**：扩展静态链接了 Mihomo 等 GPL-3.0 代码，扩展整体按 GPL-3.0 分发（见 [THIRD-PARTY-NOTICES.md](../THIRD-PARTY-NOTICES.md)）。GPL-3.0 与 App Store 的使用条款之间有公认的冲突（额外限制条款），上架 App Store 前需要评估；TestFlight / Ad Hoc / 企业分发同样涉及。
- 扩展内不支持 Tailscale、ZeroTier、EasyTier 类型的出站。
- 改变 `dns.fake-ip-range` 后热重载，TUN 地址与隧道网络会不一致，需要重启 VPN。
- `tun.route-exclude-address` 等路由类设置不生效（路由由 NetworkExtension 设置，目前是全局路由）。
- 内核日志在 App Group 的 `core/mihomo.log`，服务层的 `spec.LogFile` 不会被写入。
- 服务层在手机上启动和热重载都经 `ConfigStager.StageConfig`（`reloadPath` 的手机分支由 Android 分支提交），与设置里的 TUN 开关无关。VPN 未连接时（启动前）`StageConfig` 只把配置交到 App Group，返回 `source.yaml`，由扩展启动时生成 `config.yaml`；已连接时经扩展生成并返回 `config.yaml`。
- 每次 App 启动若服务层直接 `Start`，正在运行的 VPN 会先停后起；接管运行中的 VPN 已实现为 `core.Adopter`，服务层手机分支目前没有调用。
