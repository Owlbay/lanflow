# Linux 版

Lanflow 的 Linux 版用 MyGo 的 Linux 后端：界面用 GTK 3，运行时才加载，构建时不需要 cgo，所以在 macOS 上也能交叉编译出 Linux 包。目前先支持 x64 和 arm64，优先照顾 Ubuntu / GNOME。

## 安装包

`scripts/prepare-resources.sh linux <arch>` 和 `scripts/build-app.sh linux <arch>` 会在 `build/linux-<arch>/` 下生成以下文件：

| 文件 | 安装位置 | 更新 |
| --- | --- | --- |
| `lanflow_<版本>_<arch>.deb` | `/opt/lanflow`，命令 `/usr/bin/lanflow` | 应用内不更新，新版本重新安装 |
| `lanflow-<版本>-1.<arch>.rpm` | 同上 | 同上 |
| `lanflow-<版本>-linux-<arch>.tar.gz` + `install.sh` | 当前用户的 `~/.local/lanflow.app`，命令 `~/.local/bin/lanflow`，不需要 root | 应用内自动更新（`update-linux-<arch>.json`） |

`install.sh` 按 `uname -m` 选择架构，从最新 Release 下载对应的归档并校验签名。所有架构共用一份脚本，Release 上只放一个：

```sh
curl -fsSL https://github.com/Owlbay/lanflow/releases/latest/download/install.sh | sh
sh install.sh --uninstall
```

`mygo.json` 的 `linux` 段说明如下：
- 包依赖 GTK 3 和 `libayatana-appindicator3-1`（托盘需要）。
- 界面是原生 UI，不用 WebKitGTK（`webview: false`）。
- 桌面入口归到「网络」类。
- 安装后提供 `lanflow` 命令，`lanflow ctl …` 也可以直接用。

## 第一期支持的功能

- **托盘**：用 AppIndicator 显示。GNOME 需要 AppIndicator 扩展（Ubuntu 默认已装）。单击弹出菜单，双击打开窗口；菜单里的「打开快捷面板…」打开快捷面板（不透明底）。菜单里不显示快捷键。macOS 菜单栏上的流量图和文字在 Linux 上不显示。
- **TUN 模式**：通过权限组件 `lanflow-helper` 以 systemd 服务运行（`/etc/systemd/system/lanflow-helper.service`，Unix 套接字 `/var/run/lanflow-helper.sock` + `SO_PEERCRED` 校验），首次开启或卸载时用 `pkexec`（polkit）请求管理员权限；SELinux 强制模式下自动为组件和内核标记 `bin_t` 上下文。默认 TUN 网卡名为 `Lanflow`，Mihomo 默认按 `hijack` 模式通过 D-Bus 接管 `systemd-resolved` DNS 并通过策略路由拦截 53 端口查询。
- **系统代理**：写入 GNOME 的 `org.gnome.system.proxy`，用 `gsettings`，见 `internal/platform/sysproxy/gnome.go`。GNOME、Cinnamon、Budgie、MATE 以及读这套设置的应用（GLib、Chromium、Firefox 等）都会生效。PAC 模式写入 `autoconfig-url`。GNOME 用同一个 `mode` 在「手动」和「自动」之间切换，所以手动代理和 PAC 不能同时开着：关闭系统代理时只关「手动」，关闭 PAC 时只关「自动」。开启前会记下原来的设置，关闭时还原。找不到 `gsettings` 或 GNOME 的设置项，或者 dconf 不可用（GLib 退回内存后端，写了也不会保存）时，会明确报错，不会假装成功。
- **开机启动**：写 XDG autostart 的 `.desktop` 文件。开发构建不写。
- **密钥环**：订阅链接和节点密码的密钥存在密钥环里。密钥环锁着时，用到时才弹解锁框。
- **全局快捷键（Wayland）**：默认不注册，在「设置 › 常规」点「启用」后由桌面确认。
- **抓包用的根证书**：Lanflow 不能安装。在「抓包」页用「导出证书…」导出 `lanflow-ca.crt`，按页面写的步骤放进系统信任库（Debian、Ubuntu 用 `update-ca-certificates`，Fedora 用 `update-ca-trust`）。移除信任也要自己做。
- **控制接口**：Unix 套接字，按 `SO_PEERCRED` 识别对端进程。

## 还不支持的功能（第二期）

- **系统 DNS（非 systemd-resolved 环境）**：在启用 `systemd-resolved` 的发行版上，Mihomo 会在 TUN 开启时通过 D-Bus 自动把 DNS 指到 TUN；不使用 `systemd-resolved` 且未开启严格路由时，仍需手动调整系统 DNS 或在「高级 › TUN」开启严格路由。
- **网络信息**：读取 Wi-Fi 名称（NetworkManager），以及物理网卡绑定（`SO_BINDTODEVICE`，出口 IP 检测会用到）。
- **KDE 的系统代理**：要用 `kwriteconfig`。现在只写 GNOME 的设置，KDE 应用不会读。
- **自动安装抓包根证书**：要用 `update-ca-certificates` 和 NSS 的 `certutil`。

## 验证情况

第一期只验证了能编译（本机交叉编译 arm64 包，CI 在 Ubuntu 上跑全部测试，发布流程构建两个架构），还没有在真实的 Linux 桌面上运行过。下一步在 Parallels 里建 Ubuntu 24.04 arm64 虚拟机，测试托盘、窗口、系统代理和安装、更新流程。
