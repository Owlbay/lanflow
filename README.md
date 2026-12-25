<div align="center">

<img src="resources/icon.png" width="144" alt="Lanflow">

# Lanflow

原生界面的代理客户端，内核为 [Mihomo](https://github.com/MetaCubeX/mihomo)（Clash.Meta）

macOS · Windows · Linux · Android

[![最新版本](https://img.shields.io/github/v/release/Owlbay/lanflow?label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=2563EB)](https://github.com/Owlbay/lanflow/releases/latest)
[![CI](https://github.com/Owlbay/lanflow/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Owlbay/lanflow/actions/workflows/ci.yml)
[![许可证](https://img.shields.io/github/license/Owlbay/lanflow?label=%E8%AE%B8%E5%8F%AF%E8%AF%81&color=38BDF8)](LICENSE)

[安装](#安装) · [快速上手](#快速上手) · [功能一览](docs/features.md) · [文档](#文档) · [反馈问题](https://github.com/Owlbay/lanflow/issues)

</div>

Lanflow 用来管理订阅、切换节点、按规则分流，支持**系统代理**和 **TUN 模式**。界面用 [MyGo](https://github.com/egoist/mygo) 的原生 UI 绘制，有简体中文、English、日本語和 한국어 四种语言。

## 特点

- **关窗不断网**：代理、订阅更新和统计由后台服务负责，关掉窗口后界面进程退出、释放内存，连接不受影响。
- **看得见流量去哪**：出口图在地球上画出流量从你这里到各个出口的路线，并列出每条的速度和延迟；连接页把来源、进程、规则、代理组、节点和目标连成拓扑图。
- **订阅与聚合**：订阅链接、文件或拖入导入，自动更新，按 Wi-Fi 切换；多个订阅、配置和节点链接可以在本机合并成一个。
- **规则好上手**：从连接直接添加规则，查看命中统计，临时停用，测试某个地址会走哪条规则。
- **统计与检测**：按设备、域名、进程、规则、出口等统计流量；一页查 DNS / IPv6 / WebRTC 泄漏、出口 IP 的归属与风险评分、服务解锁。
- **不影响其他软件**：关闭系统代理后恢复原来的设置；兼容深信服 aTrust，内置 Tailscale 节点。
- **多设备同步**：配置保存为一个 `lanflow.yaml`，放进 iCloud 或任意同步盘即可共用，订阅链接和密码存在系统钥匙串。
- **可以交给 AI agent**：自带 MCP 服务和 `lanflow ctl` 命令行，权限分级，可撤销，有审计记录。
- **全局搜索**：⌘K / Ctrl+K 一个搜索框找到页面、设置、节点、订阅和规则。

以上以桌面版为准，各平台的差异见下方的平台支持和[已知限制](docs/limitations.md)。全部功能（含 HTTPS 抓包、多版本内核、WebDAV 备份等）见[功能一览](docs/features.md)。

## 平台支持

| | macOS | Windows | Linux | Android |
| --- | :---: | :---: | :---: | :---: |
| 系统要求 | 12 及以上 | 10 / 11，64 位 | x64 / arm64 | 10 及以上，arm64 |
| 系统代理 | ✅ | ✅ | GNOME | — |
| TUN | ✅ | ✅ | 暂不支持 | 系统 VPN |
| 应用内更新 | ✅ | ✅ | 仅安装脚本方式 | ✅ |

Linux 版为第一期，尚未在真实桌面上验证，详见 [docs/linux.md](docs/linux.md)；安卓版详见 [docs/phone-android.md](docs/phone-android.md)。

## 安装

从 **[最新 Release](https://github.com/Owlbay/lanflow/releases/latest)** 选择对应的文件：

| 设备 | 文件 |
| --- | --- |
| Mac（Apple 芯片） | `lanflow-<版本>-arm64.dmg` |
| Mac（Intel） | `lanflow-<版本>-amd64.dmg` |
| Windows | `lanflow-setup-<版本>-amd64.exe` |
| Ubuntu、Debian | `lanflow_<版本>_<架构>.deb` |
| Fedora、openSUSE | `lanflow-<版本>-1.<架构>.rpm` |
| Android | `lanflow-<版本>-android-arm64.apk` |

**macOS**：把 Lanflow 拖到「应用程序」。安装包未经 Apple 签名公证，首次打开会被拦截：在「系统设置 › 隐私与安全性」里点「仍要打开」，或在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/Lanflow.app
```

**Windows**：安装程序未签名，SmartScreen 提示时点「更多信息 › 仍要运行」。

**Linux**：v0.1.23 之后的版本开始提供。除了 deb / rpm，也可以不用 root、装到自己的用户目录，这样装的会在应用内自动更新：

```sh
curl -fsSL https://github.com/Owlbay/lanflow/releases/latest/download/install.sh | sh
```

**Android**：需允许浏览器或文件管理器「安装未知应用」。之后可在「设置 › 常规 › 关于」检查、下载并安装更新。

### 验证下载

<details>
<summary>校验安装包的哈希与构建来源</summary>

每个 Release 附带 `SHA256SUMS.txt`。把它和安装包放在同一目录后：

```sh
shasum -a 256 -c SHA256SUMS.txt --ignore-missing     # macOS
sha256sum -c SHA256SUMS.txt --ignore-missing         # Linux、Git Bash
```

Windows PowerShell 可用 `Get-FileHash .\lanflow-setup-<版本>-amd64.exe -Algorithm SHA256` 与 `SHA256SUMS.txt` 中的值对照。

安装包由 GitHub Actions 构建并带有构建来源证明，可用 [GitHub CLI](https://cli.github.com/) 确认它出自本仓库的发布流程：

```sh
gh attestation verify lanflow-<版本>-arm64.dmg --repo Owlbay/lanflow
```

仓库在 `CCS-HQ/lanflow` 下时发布的旧版本（v0.1.20 及以前的部分版本），证明里记录的是当时的仓库名；按上面的命令校验不通过时，把 `--repo` 换成 `CCS-HQ/lanflow` 再试。

</details>

## 快速上手

1. 打开 Lanflow，导入订阅：粘贴订阅链接，或把配置文件拖进窗口。
2. 在「概览」打开**系统代理**。需要接管不支持代理设置的程序时，再打开 **TUN**；首次使用会安装权限组件，应用本身不提权。
3. 在「代理」里选节点、测速；规则 / 全局 / 直连模式在「概览」切换。

关掉窗口不会断网；要完全退出，使用托盘（菜单栏）图标的菜单。

## 文档

| 想了解 | 看这里 |
| --- | --- |
| 全部功能 | [功能一览](docs/features.md) |
| 合并多个订阅 | [聚合订阅](docs/aggregate.md) |
| 多设备共用配置 | [配置同步](docs/config-sync.md) |
| 让 Claude 等 agent 管理 Lanflow，命令行 | [用 agent 管理 Lanflow](docs/agent.md) |
| 与其他代理软件、aTrust 一起用 | [共存](docs/coexist.md) |
| 内置 Tailscale 与 Tailscale App | [Tailscale](docs/tailscale.md) |
| HTTPS 抓包 | [HTTPS 解密](docs/capture.md) |
| 日志在哪、怎么导出诊断信息 | [日志与诊断](docs/logs.md) |
| 还有哪些没做好或没验证 | [已知限制](docs/limitations.md) |

设计与实现：[设计文档](docs/design.md)、[早期的可交互原型](docs/prototype/index.html)（已过时）、[架构](docs/architecture.md)、[后台服务与本机接口](docs/service-split.md)、[规则、覆写与 DNS](docs/advanced.md)、[出口地图](docs/exit-map.md)、[反馈上报接口](docs/feedback-api.md)。

## 参与开发

需要 `go.mod` 中声明的 Go 版本或更新：

```sh
scripts/fetch-core.sh                 # 下载 Mihomo 内核与地理数据库
go tool mygo dev                      # 运行（真实服务）
LANFLOW_FAKE=1 go tool mygo dev       # 运行（模拟数据）
go vet ./... && go tool mygo vet . && go test -shuffle=on ./...
```

目录说明、测试、CI、打包和发布见[开发文档](docs/development.md)。问题和建议欢迎提到 [Issues](https://github.com/Owlbay/lanflow/issues)。

## 许可

Lanflow 本身以 [MIT 许可证](LICENSE) 发布。

安装包里另有第三方组件，清单与许可证见 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)，许可证全文在安装包内的 `licenses/` 文件夹（macOS：`Lanflow.app/Contents/Resources/licenses/`）：

- **Mihomo** 内核为 GPL-3.0，以独立程序随包分发，未作修改（Android 版由源码编译，有一处改动，见 [docs/phone-android.md](docs/phone-android.md)）；包内附有许可证全文和对应版本源代码的地址。
- **地理数据库**来自 [MetaCubeX/meta-rules-dat](https://github.com/MetaCubeX/meta-rules-dat)。This product includes GeoLite2 Data created by MaxMind, available from <https://www.maxmind.com>.
- 地图陆地数据来自 Natural Earth（公有领域）。

## 致谢

Lanflow 的灵感来自 Clash Party，界面基于 [MyGo](https://github.com/egoist/mygo)，代理能力直接基于 [Mihomo](https://github.com/MetaCubeX/mihomo) 内核的配置与[接口](https://wiki.metacubex.one/api/)实现，代码为本项目独立编写。
