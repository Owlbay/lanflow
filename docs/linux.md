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
- **系统代理**：支持 GNOME（`gsettings` 写 `org.gnome.system.proxy`，覆盖 GNOME / Cinnamon / Budgie / MATE）、KDE（`kwriteconfig` / `kreadconfig` + D-Bus 通知）和 XFCE（`xfconf-query` / `gsettings`），见 `internal/platform/sysproxy/`。开启前会记下原来的设置，关闭时还原；缺少对应桌面工具或 dconf 退回内存后端时会明确报错，不会假装成功。
- **网络信息**：读取 `/proc/net/route` 网关与主网卡、`/etc/resolv.conf` 与 `resolvectl` DNS、Wi-Fi 名称（`iwgetid` / `nmcli`），以及物理网卡绑定（`SO_BINDTODEVICE`）。
- **开机启动**：写 XDG autostart 的 `.desktop` 文件。开发构建不写。
- **密钥环**：订阅链接和节点密码的密钥存在密钥环里。密钥环锁着时，用到时才弹解锁框。
- **全局快捷键（Wayland）**：默认不注册，在「设置 › 常规」点「启用」后由桌面确认。
- **抓包用的根证书**：Lanflow 不能安装。在「抓包」页用「导出证书…」导出 `lanflow-ca.crt`，按页面写的步骤放进系统信任库（Debian、Ubuntu 用 `update-ca-certificates`，Fedora 用 `update-ca-trust`）。移除信任也要自己做。
- **控制接口**：Unix 套接字，按 `SO_PEERCRED` 识别对端进程。

## 还不支持的功能（后续计划）

- **系统 DNS（非 systemd-resolved 环境）**：在启用 `systemd-resolved` 的发行版上，Mihomo 会在 TUN 开启时通过 D-Bus 自动把 DNS 指到 TUN；不使用 `systemd-resolved` 且系统 DNS 指向局域网路由器时，需手动改为公共 DNS 让查询经 TUN 劫持。
- **自动安装抓包根证书**：要用 `update-ca-certificates` / `update-ca-trust` 和 NSS 的 `certutil`。

## 验证情况

CI 在 Ubuntu 24.04 上运行全部单元测试与竞态检查，发布流程构建 x64 与 arm64 安装包；TUN 模式已在 Fedora 45（GNOME / SELinux Enforcing / `systemd-resolved`）真机上验证了权限组件安装、策略路由、DNS 接管与流量转发，其余桌面环境（Ubuntu、KDE、XFCE）待进一步实测。
