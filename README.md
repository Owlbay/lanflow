<div align="center">

<img src="resources/icon.png" width="144" alt="Lanflow">

# Lanflow

原生界面的代理客户端，内核为 [Mihomo](https://github.com/MetaCubeX/mihomo)（Clash.Meta）

macOS · Windows · Linux · Android

[![最新版本](https://img.shields.io/github/v/release/Owlbay/lanflow?label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=2563EB)](https://github.com/Owlbay/lanflow/releases/latest)
[![CI](https://github.com/Owlbay/lanflow/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Owlbay/lanflow/actions/workflows/ci.yml)
[![许可证](https://img.shields.io/github/license/Owlbay/lanflow?label=%E8%AE%B8%E5%8F%AF%E8%AF%81&color=38BDF8)](LICENSE)

[内存占用](#内存占用) · [安装](#安装) · [快速上手](#快速上手) · [文档](#文档) · [反馈问题](https://github.com/Owlbay/lanflow/issues)

</div>

Lanflow 用来管理订阅、切换节点、按规则分流，支持**系统代理**和 **TUN 模式**。界面用 [MyGo](https://github.com/egoist/mygo) 的原生 UI 绘制，有简体中文、English、日本語和 한국어 四种语言。

## 特点

- **关窗不断网**：代理由后台服务负责，关掉窗口后界面进程退出、释放内存，连接不受影响。
- **看得见流量去哪**：地球上画出到各个出口的路线、速度和延迟；连接页用拓扑图串起进程、规则、节点和目标。
- **订阅与聚合**：链接、文件或拖入导入，自动更新，按 Wi-Fi 切换；多个订阅可在本机合并成一个。
- **规则好上手**：从连接直接添加规则，查看命中统计，测试某个地址会走哪条规则。
- **统计与检测**：按设备、域名、进程等统计流量；检查 DNS / IPv6 / WebRTC 泄漏、出口 IP 和服务解锁。
- **与其他软件共存**：关闭系统代理后恢复原来的设置；兼容深信服 aTrust，内置 Tailscale 节点。
- **多设备同步**：配置存为一个 `lanflow.yaml`，放进 iCloud 或任意同步盘即可共用。
- **可以交给 AI agent**：自带 MCP 服务和 `lanflow ctl` 命令行，权限分级，可撤销，有审计记录。

以上以桌面版为准，更多见[功能一览](docs/features.md)，未完成或未验证的部分见[已知限制](docs/limitations.md)。

## 内存占用

只在后台运行时约 **93 MB**，打开主界面时约 **268 MB**：

| 进程 | 关闭界面 | 打开界面 |
| --- | ---: | ---: |
| 图形界面 | 0 MB | 152 MB |
| 后台服务 | 44 MB | 67 MB |
| Mihomo 内核 | 41 MB | 41 MB |
| 权限助手 | 8 MB | 8 MB |
| **合计** | **93 MB** | **268 MB** |

在一台 16 GB 内存的 Mac 上实测，实际占用随订阅规模、连接数和系统而变。

## 安装

从 **[最新 Release](https://github.com/Owlbay/lanflow/releases/latest)** 下载对应的文件：

| 系统 | 要求 | 文件 | TUN |
| --- | --- | --- | --- |
| macOS | 12 及以上 | Apple 芯片 `arm64.dmg`，Intel `amd64.dmg` | 支持 |
| Windows | 10 / 11，64 位 | `lanflow-setup-<版本>-amd64.exe` | 支持 |
| Linux | x64 / arm64 | `.deb`、`.rpm` 或下面的安装脚本 | 暂不支持 |
| Android | 10 及以上，arm64 | `android-arm64.apk` | 系统 VPN |

- **macOS**：安装包未经 Apple 公证，首次打开被拦截时，在「系统设置 › 隐私与安全性」里点「仍要打开」。
- **Windows**：安装程序未签名，SmartScreen 提示时点「更多信息 › 仍要运行」。
- **Linux**：尚未在真实桌面上验证，系统代理只支持 GNOME，详见 [Linux 版说明](docs/linux.md)。安装脚本不需要 root，并支持应用内更新：

  ```sh
  curl -fsSL https://github.com/Owlbay/lanflow/releases/latest/download/install.sh | sh
  ```

- **Android**：需允许浏览器或文件管理器「安装未知应用」，详见[安卓版说明](docs/phone-android.md)。

需要核对哈希与构建来源时，见[校验安装包](docs/verify-download.md)。

## 快速上手

1. 导入订阅：粘贴订阅链接，或把配置文件拖进窗口。
2. 在「概览」打开**系统代理**。需要接管不支持代理设置的程序时，再打开 **TUN**；首次使用会安装权限组件。
3. 在「代理」里选节点、测速；规则 / 全局 / 直连模式在「概览」切换。

要完全退出，使用托盘（菜单栏）图标的菜单。

## 文档

- **使用**：[功能一览](docs/features.md) · [聚合订阅](docs/aggregate.md) · [配置同步](docs/config-sync.md) · [规则、覆写与 DNS](docs/advanced.md) · [HTTPS 抓包](docs/capture.md) · [日志与诊断](docs/logs.md)
- **配合其他软件**：[AI agent 与命令行](docs/agent.md) · [其他代理软件与 aTrust](docs/coexist.md) · [Tailscale](docs/tailscale.md)
- **开发**：[开发文档](docs/development.md) · [架构](docs/architecture.md) · [设计](docs/design.md)

## 许可与致谢

Lanflow 以 [MIT 许可证](LICENSE)发布。随包分发的 Mihomo 内核为 GPL-3.0，与其他第三方组件一起列在 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)。

This product includes GeoLite2 Data created by MaxMind, available from <https://www.maxmind.com>.

灵感来自 Clash Party，界面基于 [MyGo](https://github.com/egoist/mygo)，代理能力基于 [Mihomo](https://github.com/MetaCubeX/mihomo)，代码为本项目独立编写。
