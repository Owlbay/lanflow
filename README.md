<div align="center">

<img src="resources/icon.png" width="112" alt="">

# Lanflow

基于 [Mihomo](https://github.com/MetaCubeX/mihomo)（Clash.Meta）内核的代理客户端，原生界面。<br>
适合已有订阅、想直接在界面里选节点和分流，不想手写配置的人。

[![最新版本](https://img.shields.io/github/v/release/Owlbay/lanflow?label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=2563EB)](https://github.com/Owlbay/lanflow/releases/latest)
[![CI](https://github.com/Owlbay/lanflow/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Owlbay/lanflow/actions/workflows/ci.yml)
[![许可证](https://img.shields.io/github/license/Owlbay/lanflow?label=%E8%AE%B8%E5%8F%AF%E8%AF%81&color=38BDF8)](LICENSE)

[安装](#安装) · [快速上手](#快速上手) · [文档](#文档) · [反馈问题](https://github.com/Owlbay/lanflow/issues)

<!-- 截图用模拟数据离屏生成：LANFLOW_SNAP_DIR=<绝对路径> LANFLOW_SNAP_ONLY=overview go test -count=1 -run '^TestSnapshots$' ./internal/view/ -->
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.webp">
  <img src="docs/images/overview-light.webp" width="860" alt="Lanflow 概览页：当前节点与总开关、上下行速度、系统代理和 TUN 开关、出口地图、订阅用量和今天的流量">
</picture>
<br>
<sub>概览页，图中为模拟数据</sub>

</div>

## 功能

- **关掉窗口，代理照常运行**：代理由后台服务负责，关窗后界面进程退出。在一台 16 GB 内存的 Mac 上实测，连同内核共占用约 93 MB，打开窗口时约 268 MB（[各进程明细](docs/architecture.md#资源占用)）。
- **看清流量去向**：地图画出你到各个出口的路线和延迟；连接页可用拓扑图查看流量经过哪条规则、哪个节点，去了哪里。
- **在界面里写规则**：从一条连接直接添加规则，查看命中次数，测试某个地址会走哪条规则。需要时也可以用 YAML 或 JavaScript 覆写。
- **合并多个订阅**：把订阅链接、配置文件和节点链接合成一个聚合订阅，在本机生成配置，不经过在线转换服务。
- **检查代理是否生效**：检测 DNS、IPv6、WebRTC 泄漏，出口 IP 的归属和风险，以及常见服务能否使用。
- **HTTPS 抓包**：只解密你指定的域名或程序，默认关闭。
- **多设备同步**：配置存成一个 `lanflow.yaml`，放进 iCloud 云盘或其他同步盘，默认关闭。安卓暂不支持同步盘，要手动导出和导入。
- **交给 AI agent 操作**：自带 MCP 服务和 `lanflow ctl` 命令行。agent 第一次修改配置前要你同意，每次修改都有记录。

界面有简体中文、English、日本語和한국어。各平台的功能不完全相同，完整列表见[功能一览](docs/features.md)。

## 安装

先了解这几件事：

- **不提供节点**：Lanflow 不销售也不附带节点或订阅，需要你自己准备。
- **安装包未签名**：没有经过 Apple 公证和微软签名，首次打开会被系统拦截，放行方法见下。
- **会改系统设置**：打开系统代理会修改系统的代理设置，关闭时恢复。TUN 首次开启需要管理员授权，安装一个权限组件；在 macOS 上，开启期间系统 DNS 会改为公共 DNS，关闭后恢复。
- **会连接第三方服务**：检查更新、定位出口和检测会访问 GitHub、Cloudflare 等。订阅、连接记录和日志存在本机，开发者不收集。

从[最新版本](https://github.com/Owlbay/lanflow/releases/latest)下载：

| 系统 | 要求 | 文件 | 接管流量的方式 | 验证情况 |
| --- | --- | --- | --- | --- |
| macOS | 12 及以上 | Apple 芯片选 `arm64.dmg`，Intel 选 `amd64.dmg` | 系统代理、TUN | TUN 在虚拟机中实测过 |
| Windows | 10 / 11，64 位 | `lanflow-setup-<版本>-amd64.exe` | 系统代理、TUN | 只有自动测试，未在真实桌面上人工验证 |
| Linux | x64 / arm64 | `.deb`、`.rpm` 或安装脚本 | 系统代理（GNOME / KDE / XFCE）、TUN（systemd + polkit） | TUN 已在 Fedora 45 实测，其余桌面待完整验证 |
| Android | 10 及以上，arm64 | `android-arm64.apk` | 系统 VPN | 主要在模拟器上验证 |

iPhone 和 iPad 版没有提供安装包，需要[自行构建](docs/phone-ios.md)。其他未完成或未验证的部分见[已知限制](docs/limitations.md)。

**首次打开**

- **macOS**：被拦截后，到「系统设置 › 隐私与安全性」点「仍要打开」。
- **Windows**：出现 SmartScreen 提示时，点「更多信息 › 仍要运行」。
- **Android**：允许浏览器或文件管理器「安装未知应用」，详见[安卓版说明](docs/phone-android.md)。

**Linux 安装脚本**：装到当前用户目录，不需要 root，可在应用内更新；`.deb` 和 `.rpm` 要手动更新。托盘图标需要 AppIndicator，详见 [Linux 版说明](docs/linux.md)。

```sh
curl -fsSL https://github.com/Owlbay/lanflow/releases/latest/download/install.sh | sh
```

**卸载前**：在「设置 › 授权」卸载权限组件；用过抓包的，再移除根证书。只删除应用不会清掉根证书。

### 验证下载

每个版本附带 `SHA256SUMS.txt` 和 GitHub 构建来源证明，核对方法见[校验安装包](docs/verify-download.md)。

## 快速上手

以电脑版为例：

1. 打开 Lanflow，同意免责声明。
2. 复制订阅链接，点「从剪贴板导入」；也可以把 `.yaml` 配置文件拖进窗口。导入后内核会自动启动。
3. 在「概览」打开「系统代理」。遇到不走系统代理的程序，再打开「TUN 模式」。
4. 在「代理」里测速、选节点。

概览出现绿点「已连接」，表示已经有应用走代理；写着「节点没有响应」时换一个节点。关闭窗口不会断开；要停止代理，从托盘（macOS 是菜单栏）图标退出 Lanflow。

手机上没有第 3 步：导入后点概览的大开关，并允许系统建立 VPN。

## 文档

| 想做什么 | 看这里 |
| --- | --- |
| 管理订阅和规则 | [聚合订阅](docs/aggregate.md) · [规则、覆写与 DNS](docs/advanced.md) |
| 同步到其他设备 | [配置同步](docs/config-sync.md) · [订阅数据与导出](docs/data-bundle.md) |
| 抓包、排查问题 | [HTTPS 抓包](docs/capture.md) · [日志与诊断](docs/logs.md) |
| 配合其他软件 | [其他代理与 aTrust](docs/coexist.md) · [Tailscale](docs/tailscale.md) · [AI agent 与命令行](docs/agent.md) |
| 参与开发 | [开发、测试与发布](docs/development.md) · [架构](docs/architecture.md) · [界面设计](docs/design.md) |

全部文档见[文档索引](docs/README.md)。

## 开发

用 Go 编写，界面基于 [MyGo](https://github.com/egoist/mygo)，所需的 Go 版本见 [go.mod](go.mod)。本地运行、测试和打包步骤见[开发文档](docs/development.md)；改界面前先读[视觉规范](DESIGN.md)。

## 许可证

Lanflow 以 [MIT 许可证](LICENSE)发布。随包分发的 Mihomo 内核使用 GPL-3.0，其他组件见[第三方组件声明](THIRD-PARTY-NOTICES.md)。

This product includes GeoLite2 Data created by MaxMind, available from <https://www.maxmind.com>.

感谢 [Mihomo](https://github.com/MetaCubeX/mihomo) 和 [MyGo](https://github.com/egoist/mygo)；产品灵感来自 Clash Party，代码为独立编写。
