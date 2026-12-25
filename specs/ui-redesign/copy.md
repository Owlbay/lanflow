# 文字清单

原则和判断方法见 [spec.md](spec.md) §7.1。每张卡只看自己那一节。

下面 552 条来自对 main `4e70c3d` 的逐页审查（T21、T26 两节是对 `f3bf547`），每条都由另一个审查者复核过。原文逐字取自代码；行号以那个提交为准，对不上时按原文搜。

- 「删」：界面和 i18n 目录里都去掉。「仅当」：只在写明的条件下出现。其余是新的写法。
- 照做会让用户看错状态、不知道后果或丢掉隐私说明时，保留原文并写进报告。
- 清单没列的文字同样按 §7.1 判断。

## 只在某种状态下出现的文字

参考图画的是默认状态，看不出这些条件。

| 页 | 文字 | 什么时候出现 |
|---|---|---|
| 概览 | 出口 IP | 已连接 |
| 概览 | 已运行、内存、本次用量；侧栏底部的模式 | 内核运行中 |
| 概览 | 走代理 / 直连的数量；侧栏的连接数 | 连接数大于 0 |
| 概览 | 订阅到期日 | 剩余不足 7 天或已过期 |
| 概览 | 「再点一次可取消」 | 正在连接 |
| 代理 | 「正在测速 3/9」 | 只测本组时；全部测速时进度在按钮上。手机按钮没有文字，两种都显示 |
| 代理 | 组的类型 | 自动测速、故障转移这类组，且组名里没写出类型 |
| 订阅 | 名称下的来源 | 来源不是链接：「本地文件」「聚合订阅」 |
| 导入 | 「导入后立即使用」 | 已有其他订阅；第一次导入时直接使用，不问 |
| 导入 | 「订阅已导入」提示 | 当前不在订阅页，例如从深链导入 |
| 抓包 | 「未解密」标签 | HTTPS 解密开启时 |
| 日志 | 级别标签 | 不是「信息」级 |
| 规则 | 分组标题 | 筛选为「全部」 |
| 规则 | 规则集的条数 | 筛选为「规则集」 |
| 网络 | 「推测」 | 位置是按节点名猜的；实测的不标 |
| 网络 | 「无法访问」 | 不通时；通的不写 |
| 网络 | 「5 分钟前测试」 | 距上次测试满 1 分钟 |
| 检测 | 服务格里的地区 | 识别到时，写在「结论 · 地区」里 |
| 统计 | 「本机」后的 IP | 有多行「本机」需要区分 |
| 更多 | 行尾的值 | 需要处理的事：「1 个错误」 |
| 设置 | 局域网地址 | 「允许局域网连接」开启后：「其他设备可通过 192.168.1.23:7890 使用代理」 |
| 设置 | 「首次开启需要安装权限组件」 | 权限组件没装 |
| 设置 | 什么是覆写 | 还没有任何覆写 |
| 设置 | 「使用中」 | 装了两个以上内核版本 |
| 设置 | 「自动同步」整行 | 同步位置不是「关闭」 |
| 设置 | 内核更新的三行 | 桌面；移动端没有内核版本管理 |
| 所有 | 「已删除」「已清空」 | 提示条带「撤销」按钮 |

## T03 对话框

| 原文 | 改成 | 位置 |
|---|---|---|
| 系统代理已关闭 | 删 | overview/page.go:405、tray_panel_controls.go:70、shell_dialogs.go:290（成功提示） |
| 由 Lanflow 开启的系统代理会恢复为关闭，内核也会停止。 | 内核也会停止。 | shell_dialogs.go:142（对话框正文） |
| 上次 Lanflow 未正常退出，系统代理仍指向 127.0.0.1:%d。如果不处理，部分应用可能无法联网。 | 上次未正常退出，系统代理仍指向 127.0.0.1:%d，部分应用可能无法联网。 | shell_dialogs.go:284（对话框正文） |

## T06 外壳、⌘K

| 原文 | 改成 | 位置 |
|---|---|---|
| 内核已启动 | 删 | overview/page.go:365、tray_panel_controls.go:47、tray_panel_nodes.go:42、palette.go:122（成功提示） |
| 内核已停止 | 删 | overview/page.go:367、tray_panel_controls.go:45、palette.go:113（成功提示） |
| 点击%s图标可以打开窗口或退出 Lanflow。 | 点击图标可打开窗口或退出 | shell.go:765（通知正文） |
| 点击查看更新内容，或稍后点侧栏顶部的 NEW | 稍后可点侧栏顶部的 NEW 查看 | shell_update.go:47 |
| 点击查看更新内容，或稍后在设置里查看 | 稍后可在设置里查看 | shell_update.go:49 |
| ↑↓ 选择 · ↩ 打开 · Esc 关闭 | 删 | palette.go:474（面板底部） |
| 系统代理已开启 | 删 | overview/page.go:407、tray_panel_controls.go:72（成功提示），shell_sidebar.go:191（侧栏状态行） |

## T08 出口图

| 原文 | 改成 | 位置 |
|---|---|---|
| 内核未启动 | 删 | overview/exitmap.go:230、exitmap_list.go:72、page.go:738、phone.go:124、phone.go:721（不含 tray_panel_nodes.go:37） |
| 直连模式 | 删 | overview/exitmap_list.go:76 |
| 流量不经过节点，无出口可显示 | 流量不经过节点 | overview/exitmap_list.go:77 |
| 当前出口 | 删 | overview/exitmap_list.go:88、phone.go:773 |
| 其他路由 | 删 | overview/exitmap_list.go:90、phone.go:775 |
| 未能经物理网卡实测你的位置，地图上的「你」按系统时区推测 | 地图上的「你」按系统时区推测 | overview/exitmap.go:786（「你的位置：未知」的 Tooltip） |
| 已更新出口位置 | 删 | overview/exitmap.go:378（成功提示） |

## T09 概览

| 原文 | 改成 | 位置 |
|---|---|---|
| 导入机场提供的订阅链接或 YAML 配置文件后即可开始使用。 | 删 | overview/page.go:279（标题「还没有订阅」下的说明） |
| 打开以让系统流量走代理 | 删 | overview/page.go:392 |
| 打开以让系统流量走代理，点击关闭提示 | 删 | overview/page.go:388（同一气泡的无障碍名称） |
| 测试全部节点延迟 | 删 | overview/page.go:132（「全部测速」按钮的 Tooltip） |
| 重启内核 | 删 | overview/page.go:170（只指 .Tooltip，Label 和按钮文字保留） |
| 复制到剪贴板 | 删 | overview/page.go:983（「复制」按钮的 Tooltip） |
| 测速完成 | %d 个可用，%d 个超时 | overview/page.go:209（成功提示） |
| 内核已启动 | 删 | overview/page.go:365、tray_panel_controls.go:47、tray_panel_nodes.go:42、palette.go:122（成功提示） |
| 内核已停止 | 删 | overview/page.go:367、tray_panel_controls.go:45、palette.go:113（成功提示） |
| 系统代理已开启 | 删 | overview/page.go:407、tray_panel_controls.go:72（成功提示），shell_sidebar.go:191（侧栏状态行） |
| 系统代理已关闭 | 删 | overview/page.go:405、tray_panel_controls.go:70、shell_dialogs.go:290（成功提示） |
| 已切换到%s模式 | 删 | overview/page.go:522、tray_panel_controls.go:137（成功提示） |
| Mihomo 内核意外退出，自动重启也失败了。系统代理已自动关闭，避免断网。 | Mihomo 内核意外退出，自动重启失败。系统代理已关闭。 | overview/page.go:451 |
| Mihomo 内核意外退出：%s。系统代理已自动关闭，避免断网。 | Mihomo 内核意外退出：%s。系统代理已关闭。 | overview/page.go:453 |
| Mihomo 内核意外退出，自动重启也失败了，VPN 已断开。 | Mihomo 内核意外退出，自动重启失败。VPN 已断开。 | overview/page.go:456 |
| 未找到 Mihomo 内核：内核文件不存在或无法执行。可下载官方内核，或选择本机已有的内核文件。 | Mihomo 内核文件不存在或无法执行 | overview/page.go:581 |
| 同步文件有待确认的改动，请查看后加载或用本机配置覆盖。 | 同步文件有待确认的改动 | overview/page.go:485 |
| 同步文件有待确认的改动；输入同步口令后可验证并加载，也可以查看后手动确认。 | 同步文件有待确认的改动，输入同步口令后可验证 | overview/page.go:487 |
| 本地文件 · 无流量信息 | 本地文件 | overview/page.go:695 |
| 内核未启动 | 删 | overview/exitmap.go:230、exitmap_list.go:72、page.go:738、phone.go:124、phone.go:721（不含 tray_panel_nodes.go:37） |
| ；目标国家：%s | 删 | overview/exitmap_routes.go，地图的读屏描述 |
| 。拖动可旋转地球，滚轮缩放，双击复位 | 桌面不变；触屏：。左右滑动可旋转地球，双指缩放，双击复位 | overview/exitmap.go，同上 |

## T10 概览（手机）

| 原文 | 改成 | 位置 |
|---|---|---|
| 内核未启动 | 删 | overview/exitmap.go:230、exitmap_list.go:72、page.go:738、phone.go:124、phone.go:721（不含 tray_panel_nodes.go:37） |
| 当前出口 | 删 | overview/exitmap_list.go:88、phone.go:773 |
| 其他路由 | 删 | overview/exitmap_list.go:90、phone.go:775 |
| 直连模式：流量不经过节点，无出口可显示 | 流量不经过节点 | overview/phone.go:724 |
| VPN 已连接 | 删 | overview/phone.go:657（成功提示） |
| VPN 已断开 | 删 | overview/phone.go:660（成功提示） |
| 轻点开启代理（同步启动内核） | 删 | overview/phone.go:271 |
| 轻点按钮连接 | 删 | overview/phone.go:466 |
| 正在启动内核并建立 VPN 隧道… | 再点一次可取消 | overview/phone.go:269 |
| 开启 VPN 后显示分流速率 | 删 | overview/phone.go:286 |
| 分流统计 | 删 | overview/phone.go:284 |

## T11 代理页

| 原文 | 改成 | 位置 |
|---|---|---|
| 换个关键词试试。 | 删 | proxies/page.go:335、proxies/phone.go:419 |
| 导入订阅或手动添加代理节点后，这里会列出代理组和节点。 | 删 | proxies/page.go:388 |
| 启动内核后才能查看和切换节点。 | 删 | proxies/page.go:405 |
| 内核已启动 | 删 | proxies/page.go:415 |
| 当前为直连模式，节点选择不生效。 | 直连模式下节点选择不生效。 | proxies/page.go:304、proxies/phone.go:294 |
| 已切换到规则模式 | 删 | proxies/page.go:306、proxies/phone.go:296 |
| 已切换到 %s | 删 | proxies/page.go:490 |
| 已固定到 %s | 删 | proxies/page.go:513 |
| 已取消固定，恢复自动选择 | 删 | proxies/page.go:534 |
| 测速完成 | 删 | proxies/page.go:551 |
| 依次测试所有组的延迟（⌘R） | ⌘R | proxies/page.go:234，「全部测速」按钮悬停提示 |
| 依次测试所有组的延迟（Ctrl+R） | Ctrl+R | proxies/page.go:236，「全部测速」按钮悬停提示 |
| 链路已停用，命中它的流量被拒绝 | 命中它的流量会被拒绝 | proxies/group.go:398（桌面，前面已有「已停用」标签；phone.go:312 没有标签，保留原文） |
| 已将「%s」设为主代理组 | 删 | proxies/group.go:454、proxies/phone.go:149 |
| %d 个代理集合 | %d 个 | proxies/providers.go:46，标题「代理集合」旁 |
| 更新全部代理集合 | 全部更新 | proxies/providers.go:65，按钮上的可见文字（58 行的无障碍名称保留全称） |
| 重新下载该代理集合 | 更新 | proxies/providers.go:149，刷新图标悬停提示 |
| 测试该集合中所有节点的延迟 | 测速 | proxies/providers.go:160，闪电图标悬停提示 |
| 已更新「%s」 | 删 | proxies/providers.go:158 |
| 删除后会重新生成配置。 | 删 | proxies/manual_dialog.go:419、proxies/node.go:438 |

## T12 手动节点、链式代理

| 原文 | 改成 | 位置 |
|---|---|---|
| 删除后会重新生成配置。 | 删 | proxies/manual_dialog.go:419、proxies/node.go:438 |
| 节点已保存 | 删 | proxies/manual_dialog.go:353 |
| Mihomo 通过 trojan 协议 + 传输层 + ss-opts 兼容 Trojan Go；不支持 Trojan Go 原生 mux。 | 不支持 Trojan Go 原生 mux。 | proxies/manual_dialog.go:373 |
| 例如：香港节点 01 | 删 | proxies/manual_dialog.go:377，名称输入框占位 |
| 例如：家宽中转 · 东京 | 删 | proxies/chains.go:394，名称输入框占位 |
| 让流量依次经过几个节点：入口 → … → 落地。每条链路会成为一个同名的代理组，放进「%s」组，也可以作为规则的目标。 | 流量依次经过多个节点。每条链路是「%s」组里的一个同名代理组，也可作为规则的目标。 | proxies/chains.go:216，对话框开头说明 |
| 已启用「%s」 | 删 | proxies/chains.go:290 |
| 已停用「%s」 | 删 | proxies/chains.go:292 |
| 链路「%s」已保存 | 删 | proxies/chains.go:501 |
| 入口可以是节点或代理组；中间与落地只能是配置里的节点（订阅提供方的节点需先放进一个代理组，作为入口使用）。会绕回链路自身的代理组不能做入口。 | 代理集合里的节点不能直接选；先放进一个代理组，再把该组选为入口。 | proxies/chains.go:451，编辑器说明 |

## T13 订阅与导入

| 原文 | 改成 | 位置 |
|---|---|---|
| 双击切换订阅 · 可将 YAML 文件拖到此处导入 | 删 | subs/page.go:219 |
| 从订阅链接导入，或选择一个 .yaml / .yml 配置文件。 | 删 | subs/phone.go:94（手机空状态说明） |
| 更新（重新读取文件） | 更新 | subs/page.go:420（行菜单，本地文件） |
| 更新（重新下载来源并生成） | 更新 | subs/page.go:422（行菜单，聚合订阅） |
| 已更新「%s」 | 删 | subs/page.go:490（单个更新成功提示） |
| 已重新读取「%s」 | 删 | subs/page.go:492（本地文件更新成功提示） |
| 订阅已更新 | 删 | subs/page.go:534（全部更新成功提示） |
| 已切换到 %s | 删 | subs/page.go:517（切换成功提示） |
| 从链接导入订阅 | 从链接导入 | subs/dialogs.go:238 |
| 名称（可选） | 名称 | subs/dialogs.go:245 |
| i18n.T("下载"), i18n.T("校验"), i18n.T("完成") | 删 | subs/dialogs.go:259（下载中显示的「下载 → 校验 → 完成」步骤行，整行删除） |
| 请输入以 http:// 或 https:// 开头的订阅链接。 | 链接须以 http:// 或 https:// 开头。 | subs/dialogs.go:319、456 |
| 已导入并切换到 %s | 只在当前页面不是订阅页时显示 | subs/dialogs.go:387（导入并使用成功）；389 的「订阅已导入」同样处理 |
| 留空使用默认 User-Agent | 留空使用默认值 | subs/dialogs.go:252、410；aggregate_left.go:848；aggregate_phone.go:811 |
| 订阅下载到本地的原始 YAML（只读，未应用覆写）。%s 查找。 | 原始内容，未应用覆写。%s 查找。 | subs/dialogs.go:125（手机没有 ⌘F，手机上只留前一句） |
| 从订阅链接、节点链接或 YAML 生成自己的订阅：节点筛选、代理组和分流规则都可以在这里编辑，之后随时回来修改、更新。 | 把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。 | subs/aggregate_list.go:102；phone.go:294（空状态说明） |
| 聚合订阅也会出现在「订阅」页，可以和其他订阅一样切换使用。 | 删 | subs/aggregate_list.go:118；phone.go:309（列表底部） |
| 使用 Lanflow 自带的 GeoSite / GeoIP 数据库，启动内核不需要下载规则；少数只有远程版的 IP 规则集会被跳过。 | 不需要下载规则；少数只有远程版的 IP 规则集会被跳过。 | subs/aggregate_left.go:582；aggregate_phone.go:618 |
| 方法一：搜索规则集 | 搜索规则集 | subs/aggregate_left.go:703；aggregate_phone.go:718 |
| 方法二：手动添加规则 | 手动添加 | subs/aggregate_left.go:723；aggregate_phone.go:723 |
| 全部规则可调整顺序，MATCH 固定在最后。 | MATCH 固定在最后。 | subs/aggregate_left.go:780；aggregate_phone.go:766 |
| 到了自动更新时间，Lanflow 会重新下载各来源并重新生成配置。 | 删 | subs/aggregate_left.go:857；aggregate_phone.go:822 |
| 导入后立即使用 | 删 | subs/aggregate_left.go:855（只删桌面左栏「订阅设置」里的这一个；aggregate_phone.go:819 是手机唯一的一处，保留） |
| i18n.T("中转组名称"), &r.Name, i18n.T("中转组名称") | i18n.T("中转组名称"), &r.Name, "" | subs/aggregate_phone.go:589 的最后一个参数（占位文字）；582 的标签和 589 的无障碍名称保留，桌面 aggregate_left.go:539 没有可见标签也保留 |
| 规则值，例如 example.com | 例如 example.com | subs/aggregate_phone.go:727（占位文字；桌面 aggregate_left.go:731 没有可见标签，不改） |

## T14 聚合订阅

| 原文 | 改成 | 位置 |
|---|---|---|
| 多个来源合成一个订阅，在本机编辑维护 | 删 | subs/aggregate_list.go:72（页面副标题） |
| 从订阅链接、节点链接或 YAML 生成自己的订阅：节点筛选、代理组和分流规则都可以在这里编辑，之后随时回来修改、更新。 | 把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。 | subs/aggregate_list.go:102；phone.go:294（空状态说明） |
| 聚合订阅也会出现在「订阅」页，可以和其他订阅一样切换使用。 | 删 | subs/aggregate_list.go:118；phone.go:309（列表底部） |
| 重新下载来源并生成 | 更新 | subs/aggregate_list.go:181（刷新图标的悬停提示） |
| 每行一条分享链接，也可以粘贴 Clash YAML 格式的节点（单个、列表或带 proxies 的配置），两种可以混在一起。 | 每行一条分享链接，也可以粘贴 Clash YAML 节点，两种可混用。 | subs/aggregate_left.go:290（节点链接输入框下） |
| 使用这个订阅上次下载的内容；先更新它，再更新聚合订阅即可拿到新节点。 | 使用它上次下载的内容，要拿新节点请先更新它。 | subs/aggregate_left.go:298（来源为已有订阅时） |
| 选择并应用你保存的配置模板 | 删 | subs/aggregate_left.go:391（「我的模板」卡片说明；已选中时的「当前：%s」保留） |
| 使用 Lanflow 自带的 GeoSite / GeoIP 数据库，启动内核不需要下载规则；少数只有远程版的 IP 规则集会被跳过。 | 不需要下载规则；少数只有远程版的 IP 规则集会被跳过。 | subs/aggregate_left.go:582；aggregate_phone.go:618 |
| 方法一：搜索规则集 | 搜索规则集 | subs/aggregate_left.go:703；aggregate_phone.go:718 |
| 方法二：手动添加规则 | 手动添加 | subs/aggregate_left.go:723；aggregate_phone.go:723 |
| %d 规则 | 删 | subs/aggregate_left.go:706（搜索规则集标题右侧） |
| 可调 %d / 全部 %d | %d | subs/aggregate_left.go:72（「规则管理」标题右侧） |
| 全部规则可调整顺序，MATCH 固定在最后。 | MATCH 固定在最后。 | subs/aggregate_left.go:780；aggregate_phone.go:766 |
| 到了自动更新时间，Lanflow 会重新下载各来源并重新生成配置。 | 删 | subs/aggregate_left.go:857；aggregate_phone.go:822 |
| 导入后立即使用 | 删 | subs/aggregate_left.go:855（只删桌面左栏「订阅设置」里的这一个；aggregate_phone.go:819 是手机唯一的一处，保留） |
| 保留正则（匹配任意一条即保留，留空保留全部） | 保留正则（留空保留全部） | subs/aggregate_dialogs.go:189 |
| 排除正则（命中任意一条即排除） | 排除正则 | subs/aggregate_dialogs.go:192 |
| 默认排除剩余流量、到期时间等信息条目。 | 删 | subs/aggregate_dialogs.go:198 |
| 按顺序把节点名称中匹配的部分替换掉，替换内容可用 $1 引用分组；之后再加来源的名称前缀，重名的节点自动编号。 | 按顺序用正则替换节点名称，可用 $1 引用分组；来源的名称前缀在替换之后才加。 | subs/aggregate_dialogs.go:222 |
| 名称（代理组在配置中的名称） | 名称 | subs/aggregate_dialogs.go:307 |
| 手动选择：默认跟随节点选择；自动测速 / 故障转移 / 负载均衡：在匹配的节点中自动挑选；拦截、直连：默认拒绝或直连，可再切换。 | 只显示当前所选类型的那一句，如选「手动选择」时写「默认跟随节点选择。」 | subs/aggregate_dialogs.go:316 |
| 共 %d 个规则集：GeoSite 分类与 GeoIP 国家 / 服务。选好目标代理组，点规则集即可添加。 | 点规则集，添加到所选代理组。 | subs/aggregate_dialogs.go:417 |
| 保存代理组、规则、节点处理与基础配置，不含来源。之后可在快捷模式「我的模板」里套用。 | 不含来源。之后在快捷模式的「我的模板」里套用。 | subs/aggregate_dialogs.go:546 |
| 添加节点后显示可视化关系图 | 还没有预览 | subs/aggregate_right.go:70（空状态标题） |
| 在左侧填好来源，点「生成配置」查看结果。\n预览不会保存。 | 在左侧填好来源，点「生成配置」预览，不会保存。 | subs/aggregate_right.go:66（桌面空状态说明） |
| 在「配置」里填好来源，点「生成配置」查看结果。\n预览不会保存。 | 在「配置」里填好来源，点「生成配置」预览，不会保存。 | subs/aggregate_right.go:68（手机空状态说明） |
| 共 %d 个 | 删 | subs/aggregate_right.go:179（「节点列表」标题右侧） |
| 已导入 Lanflow：「%s」 | 删（保存后回到列表，看得见；内核没启动的提示保留） | subs/aggregate.go saveAggregate |
| 已套用模板「%s」 | 删（快捷模式里写「当前：%s」） | subs/aggregate_dialogs.go 我的模板 |
| 聚合订阅已修改但尚未保存。 | 删 | subs/aggregate_phone.go:70（放弃修改确认框正文） |
| i18n.T("中转组名称"), &r.Name, i18n.T("中转组名称") | i18n.T("中转组名称"), &r.Name, "" | subs/aggregate_phone.go:589 的最后一个参数（占位文字）；582 的标签和 589 的无障碍名称保留，桌面 aggregate_left.go:539 没有可见标签也保留 |
| 规则值，例如 example.com | 例如 example.com | subs/aggregate_phone.go:727（占位文字；桌面 aggregate_left.go:731 没有可见标签，不改） |
| %d 个来源 · 模板名 | %d 个节点 · %d 个代理组 | subs/aggregate_list.go，手机卡片，与桌面一致 |
| 更新于 … | 来源名，右边写「2 小时前」 | 同上 |
| （新增） | 已保存「%s」 | 保存成功且人不在聚合页时 |
| （新增） | 保存「%s」失败：%s | 保存失败且看不到编辑器时 |

## T15 连接页

| 原文 | 改成 | 位置 |
|---|---|---|
| 启动内核后这里会实时显示经过 Lanflow 的连接。 | 删 | conns/page.go；conns/phone.go |
| %d 个活动连接 | 删 | conns/page.go（页头副标题，i18n.Tn） |
| 内核已启动 | 删 | conns/page.go，启动成功提示 |
| 应用会自动重新建立需要的连接。 | 应用会按需自动重连。 | conns/page.go；conns/phone.go，断开确认框正文 |
| 断开的连接会在这里保留最近 500 条，仅保存在内存中。 | 只保留最近 500 条，退出 Lanflow 后清空。 | conns/page.go；conns/phone.go |
| 有连接经过 Lanflow 时，这里会画出它们从设备到目标的路径。 | 删 | conns/topology.go，拓扑空状态 |
| 链式代理的前置跳：Lanflow 与内核为下一跳建立的连接，流量已计入它所服务的连接 | 为链式代理的下一跳建立的连接，流量已计入它所服务的连接 | conns/rows.go，「链路前置」的悬停说明 |
| 已断开全部连接 | 删（行消失即是结果） | conns/page.go、phone.go，断开全部后的提示 |
| 已断开 %d 个连接 | 删（同上） | conns/page.go，断开筛选结果后的提示 |
| 链路（列标题） | 出口 | conns/page.go，表格列标题；详情里仍叫「链路」 |
| 活动 / 已关闭 | 活动 %d / 已关闭 %d | 分段控件，带数量，取代页头副标题 |
| 更多（行尾按钮） | 更多操作 | 行尾 ⋯ 的无障碍名称 |
| 筛选与导出、拓扑选项 | 删 | 页头 ⋯ 统一叫「更多」 |

## T16 抓包页

| 原文 | 改成 | 位置 |
|---|---|---|
| 开启后可按域名或程序解密 HTTPS 请求，查看请求与响应的完整内容。 | 按域名或程序解密 HTTPS，查看请求和响应内容。 | capture/page.go:254，抓包未启用的空状态 |
| 已启用抓包 | 删 | capture/page.go:258 |
| 已关闭解密 | 删 | capture/page.go:385 |
| 在后台扫描请求/响应头、已解码正文和 WebSocket 文本消息 | 搜索请求头、响应头、正文和 WebSocket 文本消息 | capture/page.go:370，「搜正文」悬停说明 |
| 暂停后不再跟踪连接、不再解密和保存请求，节省资源 | 暂停期间的请求不会解密，也不会保存 | capture/page.go:374，「暂停记录」悬停说明 |
| 恢复记录请求 | 删 | capture/page.go:376，「继续记录」悬停说明 |
| 已暂停（%s） | 仅抓包页头写「已暂停」；侧栏提示（shell_sidebar.go:185）和托盘继续写「已暂停（原因）」 | capture/page.go:233，页头状态文字 |
| 检测到 %d 个旧版 Lanflow 根证书仍留在系统信任库中（之前安装的残留）。 | 系统信任库中还有 %d 个旧版 Lanflow 根证书。 | capture/page.go:486（i18n.Tn） |
| 会从当前用户的系统信任库中移除不再使用的旧版 Lanflow 根证书（系统可能弹窗要求确认）。 | 会从系统信任库中移除，系统可能弹窗要求确认。 | capture/page.go:489，清理旧证书确认框正文 |
| 不跟踪连接，解密进程原样转发、不保存请求。点「继续记录」恢复。 | 暂停期间的请求不会解密，也不会保存。 | capture/page.go:604，记录暂停的空状态 |
| 在列表中右键一个请求选择「解密此主机」或「解密此程序」，之后的请求会显示完整内容。 | 右键一个请求，选择解密它的主机或程序。 | capture/page.go:608，只看已解密时的空状态 |
| 本机发出的请求会出现在这里。选中一个可以解密它的主机或程序，查看 HTTPS 内容。 | 删 | capture/page.go:610，等待请求的空状态 |
| HTTPS 解密只用于查看本机上你自己的应用发出了什么。不会解密局域网中其他设备的流量。 | 只解密本机上你选中的网站和程序，不解密局域网中其他设备的流量。 | capture/editor.go:24，首次说明第一条 |
| 每行一个，写法与上面的域名相同且必须已在上面选中：这些目标解析到内网地址（10.x、172.16-31.x、192.168.x 等）或是 .local/.lan/.corp 时仍然抓包，回流后照常按企业直连出站 | 每行一个，必须与上面的某一行完全相同。它们解析到内网地址（10.x、172.16-31.x、192.168.x 等）或是 .local/.lan/.corp 时仍然抓包 | capture/editor.go:75，「允许内网地址」说明 |
| 这些主机从不解密；内置条目可逐条停用 | 这些主机从不解密 | capture/editor.go:102，「跳过」说明 |
| 输入域名、域名:端口或网址，逐项说明为什么能或不能抓包（检查的是已保存的选择） | 输入域名、域名:端口或网址，检查它能否抓包。只按已保存的选择检查 | capture/editor.go:146，「检查目标」说明 |
| 将添加选择项「%s」（只匹配这个主机名；要包含子域名请在选择中写成 +.%s）。 | 只匹配这个主机名；要包含子域名，请在选择中写成 +.%s。 | capture/editor.go:263，解密主机确认框正文 |
| 将添加选择项「%s」：这个程序（及其辅助进程）访问的所有 HTTPS 主机都会解密，跳过列表除外。 | 这个程序（及其辅助进程）访问的所有 HTTPS 主机都会解密，跳过列表除外。 | capture/editor.go:270，解密程序确认框正文（macOS） |
| 将添加选择项「%s」：这个程序访问的所有 HTTPS 主机都会解密，跳过列表除外。 | 这个程序访问的所有 HTTPS 主机都会解密，跳过列表除外。 | capture/editor.go:272，解密程序确认框正文（非 macOS） |
| 已在解密选择中：这条连接建立于解密生效之前，之后的新请求会显示完整内容。 | 这条连接建立于解密生效之前，新请求会显示完整内容。 | capture/conns.go:213，请求详情 |
| 已在解密选择中，开启解密后新的请求会显示完整内容。 | 已选择解密，开启 HTTPS 解密后，新请求会显示完整内容。 | capture/conns.go:215，请求详情 |
| 未解密：只能看到主机名、程序和流量。解密这个主机或程序后，之后的请求会显示方法、路径、头和正文。 | 解密后，新请求会显示方法、路径、头和正文。 | capture/conns.go:219，请求详情 |
| 在「选择…」中添加这个域名。等三条 | 「选择…」改为「选择范围…」 | internal/app/capture_check.go，检查目标的建议 |

## T17 日志页

| 原文 | 改成 | 位置 |
|---|---|---|
| 已暂停。按「继续」恢复接收新日志。 | 删 | logs/page.go:289，暂停时的空状态 |
| Lanflow 自身的操作和错误会记录在这里。 | 删 | logs/page.go:291，Lanflow 日志空状态 |
| 内核运行时，连接、DNS 和错误记录会实时显示在这里。 | 仅当：内核运行时不显示第二行；内核没启动时改为「内核未启动」 | logs/page.go:293，内核日志空状态 |
| 内核：Mihomo 的运行日志；Lanflow：Lanflow 自己的操作记录、提示和错误 | 内核：连接、DNS 和节点；Lanflow：应用自身的操作和错误 | logs/page.go:386，日志来源切换的悬停说明 |
| 日志输出已暂停 | 删 | logs/page.go:516，暂停横幅 |

## T18 规则页

| 原文 | 改成 | 位置 |
|---|---|---|
| 启动内核后这里会显示当前生效的规则及命中次数。 | 删 | rules/page.go；rules/phone.go |
| 优先于订阅规则，修改后自动重新加载配置 | 优先于订阅规则 | rules/page.go；rules/phone.go |
| 还没有自定义规则。可点击「添加规则」，或在连接页选中一条连接后添加。 | 还没有自定义规则。也可以在连接页从一条连接添加。 | rules/page.go；rules/phone.go |
| 输入域名或 IP，查看会命中哪条规则 | 删 | rules/page.go，测试按钮的悬停说明 |
| 测试… | 测试地址 | rules/page.go、phone.go，按钮 |
| 删除后会重新生成配置并让内核重新加载。 | 删 | rules/page.go；rules/phone.go；rules/ruleform/form.go，删除规则确认框正文 |
| 规则已删除 | 只在提示带「撤销」按钮时出现 | rules/page.go；rules/phone.go；rules/ruleform/form.go |
| 命中次数自上次加载配置起统计。「停用」只在本次运行有效，重新加载配置后恢复；要长期修改，请使用自定义规则或覆写。 | 仅当：有规则被停用时才显示「停用的规则在重新加载配置后恢复；要长期停用，请用自定义规则或覆写。」；「命中次数自上次加载配置起统计」改为「命中」列头的悬停说明 | rules/page.go；rules/phone.go，订阅规则页脚 |
| 订阅引用的 rule-providers，可单独更新 | 删 | rules/page.go；rules/phone.go，规则集分组说明 |
| 测试会经内核实际访问一次该地址，再读取命中的规则。 | 测试会实际访问一次该地址。 | rules/testdialog.go，测试对话框底部 |
| 内核没有报告命中的规则，可能是该地址无法访问。 | 可能是该地址无法访问。 | rules/testdialog.go，测试无结果 |
| 自定义规则排在订阅规则之前，保存后会重新生成配置并让内核重新加载。 | 优先于订阅规则 | rules/ruleform/form.go，添加规则对话框底部 |
| 共 %d 条 | 删 | 分组标题旁；订阅规则旁改为当前订阅名 |
| 删除规则「%s」？、删除这条规则？ | 删 | 不再确认，改为「已删除「%s」」加「撤销」 |
| 仅本次运行有效，重新加载配置后恢复 | 删 | 「停用」的说明，并入上面有规则停用时的那句 |
| 规则操作（行尾按钮） | 更多 %s | 行尾 ⋯ 的无障碍名称 |
| 类型 RULE-SET | 规则集 | 类型列；其余没有中文名的类型保持配置里的写法，如 GEOSITE |
| 保存中… | 删 | rules/ruleform/form.go，保存按钮改为转圈 |
| （新增） | 全部状态 | 状态菜单：全部状态 / 已命中 / 已停用 |
| （新增） | 按命中排序 | 手机右上角 ⋯ |
| 分段「订阅」的英文 Subscriptions | 手机上 Subs，读屏不变 | rules/phone.go（T53） |
| （新增） | 订阅中没有规则集、没有匹配“%s”的规则集 | 规则集分类为空时 |
| 规则已保存 | 仅当：保存的规则被搜索、状态或分类挡住，列表里看不到时才弹 | rules/ruleform/form.go；rules/page.go |
| （新增） | 规则已变化，请重试。、没有读到规则，请重试。 | rules/table.go、rules/page.go，停用、恢复或恢复全部时找不到规则 |

## T19 网络页

| 原文 | 改成 | 位置 |
|---|---|---|
| 分别经代理和直连访问一次 | 删 | netpage/sites.go:40、88 |
| 网站连通性 | 删 | netpage/sites.go:35、88 的可见标题（119 行表格的无障碍名称保留） |
| 已添加「%s」 | 删 | netpage/sites.go:201 |
| 例如 Netflix | 留空则用域名 | netpage/sites.go:154，名称输入框占位 |
| DNS 查询 | 删 | netpage/dns.go:30、62 的区块标题 |
| 查询经由内核的解析器；Fake-IP 模式下同时显示应用实际拿到的地址和解析到的真实地址 | 删 | netpage/dns.go:115，「查询」按钮悬停提示 |
| 应用拿到的是内核分配的虚拟地址；连接建立时内核按规则分流，需要时再用真实地址连接。 | Fake-IP 是内核分配的虚拟地址，连接时再按规则分流。 | netpage/dns.go:177 |
| 这是 Fake-IP：应用拿到的是内核分配的虚拟地址，连接建立时内核再按规则解析真实地址并分流。 | Fake-IP 是内核分配的虚拟地址，连接时再按规则分流。 | netpage/dns.go:183 |
| 正在获取本机公网地址… | 正在获取… | netpage/exits.go:59 |
| 已连接，本机流量经 Lanflow | 已开启 | netpage/status.go:122，手机「VPN」行 |
| 本机套接字，仅 Lanflow 可访问 | 删 | netpage/status.go:93，「控制接口」整行去掉 |
| 本机命名管道，仅 Lanflow 可访问 | 删 | netpage/status.go:95，「控制接口」整行去掉（Windows） |
| 已启用 · 内网网段 %d 个 · 内网域名 %d 个 | 已开启 | netpage/status.go:175，「aTrust 兼容」行 |
| 跟随订阅（订阅未设置，使用内核默认值） | 内核默认值（订阅未设置） | netpage/status.go:202，嗅探和 DNS 的来源 |
| 直连 · 本机公网 | 直连出口 | netpage，卡片标题（按参考图） |
| 实测 | 删 | netpage，两张出口卡的标签（§7.1）；推测仍标 |
| 指向 Lanflow 127.0.0.1:%d | 已开启 | netpage，「系统代理」行，端口在下一行 |
| 未连接 | 未开启 | netpage，手机和平板的「VPN」行 |
| 未分配公网地址 | 无公网地址 | netpage，「IPv6」行（按参考图） |
| Wi-Fi 名称 | 删 | netpage，并入「网络接口」一行（按参考图） |
| 经内核的解析器 | 删 | netpage，DNS 查询的区块说明 |
| 重新读取本机网络、公网地址和网站连通性 | 删 | netpage，「重新测试」悬停提示 |
| 查询中… | 删 | netpage，查询按钮改为转圈 |
| 已删除网站 | 已删除「%s」 | netpage，带撤销 |
| 超时 | 无法访问 | netpage/sites.go、chain.go，连通性不通时；链路上所有网站都不通时。英文 Failed |
| CF 机房 | 删 | netpage/exits.go，连同值一起 |
| （新增） | 「5 分钟前测试」「今天 12:30 测试」「昨天测试」「2026-11-11 测试」 | netpage/exits.go，代理出口地址下，距实测满 1 分钟时 |

## T20 统计页

| 原文 | 改成 | 位置 |
|---|---|---|
| 内核运行时，经过 Lanflow 的流量会按设备、域名、进程等在这里汇总。 | 删 | stats/page.go:194；stats/phone.go:40 |
| 统计已重置 | 删 | stats/page.go:239；stats/phone.go:103 |
| 今天（按小时） | 选「今天」时：按流量写「流量」，按请求数写「请求」；其他范围仍写「最近 30 天」 | stats/page.go:338，图表标题 |
| 下载为实色，上传为浅色叠加在上方 | 删 | stats/page.go:357，下载/上传图例的悬停说明 |
| 导出 | 导出… | 页头按钮 |
| 上传、下载、总计、请求数、设备数（五张卡） | 下载、上传、请求、设备（四张卡，去掉总计） | 数字卡 |
| 峰值 %s | 删 | 图表 |
| 下载、上传（灰色深浅的图例） | 删；只有没有出口记录的旧数据保留，分别用蓝、紫 | 图例 |
| 按流量 / 按请求数（分段，名称「统计指标」） | 收进 ⋯；按请求数看 30 天时，标题旁写「请求」 | 图表 |
| （新增） | 「按名称排序」「按上传排序」「按下载排序」「按最近活动排序」 | ⋯ |
| 表头「名称」「请求数」「上传」「下载」「总计」「占比」「最近活动」 | 删；行里写「%s 次」，上传、下载、最近活动在行菜单第一项 | 列表 |
| 另有 %d 项未列出，搜索可以找到 | 删（列表现在全部列出） | 手机列表 |
| 本周、本月的英文 | 手机上 Week、Month | 时间范围 |
| 代理（分类） | 出口 | stats/page.go |

## T21 检测页

行号以 main `f3bf547` 为准。PR #163 之前的旧清单已随旧页面消失。`specs/merge-probe-page` 已拍板决策里写明的文字不改。

| 原文 | 改成 | 位置 |
|---|---|---|
| 点「开始检测」，一次查完本机泄漏、出口 IP 和 %d 项服务。 | 包括本机泄漏、出口 IP 和 %d 项服务。 | probe/verdict.go:118 |
| 点「开始检测」，查出口 IP 和 %d 项服务；本机泄漏需要内核运行。 | 包括出口 IP 和 %d 项服务。 | probe/verdict.go:116 |
| 选择其他出口后再检测。 | 删 | probe/verdict.go:112 |
| 启动内核后再检测，或选择直连。 | 删 | probe/verdict.go:114 |
| 内核未启动：只能检测直连出口。 | 内核未启动：启动后再检测，或选择直连。 | probe/page.go:224 |
| 正在取得出口地址… | 删 | probe/verdict.go:89 |
| 网络已变化，请重新检测 | 已过期 | probe/verdict.go:206、256、337、371（文字来自 internal/app/probe.go:82–90、leak.go:71） |
| %d 项正常 | 仅当同一格有「需注意」或「未确认」的项时显示；全部正常时不写 | probe/verdict.go:245 |
| 全部可用 | 删 | probe/verdict.go:360 |
| 未检测 | 删（只删服务格里的这一行） | probe/draw.go:547（文字来自 rows.go:198；手机 phone.go:212 同用 tileText） |
| 检测开始时还没有启用，所以没有结果；重新检测后才会访问它的来源。 | 删 | probe/exit.go:166 |
| 没有取得出口地址：%s | %s | probe/exit.go:286；probe/more.go:145（文字来自 internal/app/probe.go:762） |
| 本轮没有取得出口地址 | 没有地址，无法判断 | probe/exit.go:299 |
| 这是缓存的地址，归属只来自本地库，不代表出口现在的情况。 | 删 | probe/exit.go:295 |
| 只说明本次检测中不同网站看到的地址不同，不代表节点一定会轮换地址。 | 不同网站看到的地址不同，不代表节点会轮换地址。 | probe/exit.go:317 |
| 地址 | 删（只删「地址」行明细里的「地址：<IP> · IPv4」这一条） | probe/exit.go:344 |
| 看到它的来源 | 仅当只有一个出口地址时显示 | probe/exit.go:344 |
| 不同 | 仅当：「与直连地址」这一条仅当相同时显示，连同标签一起隐藏 | probe/exit.go:356 |
| 一致 | 删 | probe/exit.go:527 |
| 分数越高风险越大；各来源的评分标准不同，不合并计算。 | 分数越高风险越大；各来源的评分标准不同。 | probe/exit.go:664 |
| %s（登记信息，不代表地址所在地） | %s（不代表地址所在地） | probe/exit.go:725 |
| 同一网段可以由多个 ASN 宣告，这本身不是异常。 | 同一网段由多个 ASN 宣告不是异常。 | probe/exit.go:781 |
| 本轮未测到只说明这次没有收到回应，不代表节点不支持。 | 仅当 IPv4 或 IPv6 显示「本轮未测到」时出现，原句不变 | probe/exit.go:904 |
| 经节点时，建链与握手包含连接节点、连接目标和 TLS 握手，不能拆开。 | 建链与握手包含连接节点、连接目标和 TLS 握手。 | probe/exit.go:941 |
| Cloudflare 没有回应时改问 ipify。近期成功率只统计 Lanflow 本次启动以来最近 20 次请求。 | 近期成功率只统计本次启动以来最近 20 次请求。 | probe/exit.go:986 |
| %s 已返回 | 仅当还有来源在检测中时显示（后面接「其余检测中…」） | probe/exit.go:1027 |
| 不在名单中只说明这些名单没有收录，不代表地址是住宅或安全。 | 不在名单中不代表地址是住宅或安全。 | probe/lists.go:290 |
| 下载完成后自动比对，不必重新检测。 | 删 | probe/lists.go:342 |
| 查本机，与所选出口无关 | 与所选出口无关 | probe/leak.go:33 |
| 下次检测时与其他域名一起对比三路解析结果 | 删 | probe/draw.go:414 |
| 只说明这几轮观察到的情况。没有测到的一轮不算换过地址，IPv4 与 IPv6 分别比较。 | 没有测到的一轮不算换过地址，IPv4 与 IPv6 分别比较。 | probe/more.go:93 |
| 列出最近 20 条，记录保留 30 天。不存 IP 地址，编号相同就是同一个地址。变化只在同一地址族、同一网络内比较。 | 有记录时显示原句；暂无记录时只写「记录保留 30 天，不存 IP 地址。」 | probe/more.go:179（文字在 218 行） |
| 已清除检测历史 | 仅当从「检测设置」里清除时弹出 | probe/settings.go:51 |
| 经所选出口访问，下次检测起生效；选直连时对方看到的是本机公网 IP | 经所选出口访问；选直连时对方看到的是本机公网 IP | probe/settings.go:75 |
| 更新名单 | 名单 | probe/settings.go:91 |
| 检测时一并访问 GitHub、GitHub Copilot、Docker Hub、npm、PyPI、Google 和 Apple，只看能否连上，不登录账号。它们会看到出口 IP。 | 访问 GitHub、GitHub Copilot、Docker Hub、npm、PyPI、Google 和 Apple，只看能否连上，不登录账号。它们会看到出口 IP。 | probe/settings.go:95 |
| 只存在本机，保留 30 天；不存 IP 地址和节点名，不进入同步、备份和诊断包。关闭后不再记录，已有记录保留。 | 只存在本机，保留 30 天；不存 IP 地址和节点名，不进入同步、备份和诊断包。关闭后已有记录保留。 | probe/settings.go:99 |
| 清除历史 | 全部出口的记录 | probe/settings.go:100 |
| 删除全部出口的检测记录 | 删 | probe/settings.go:100 |
| 首次检测时下载，全部约 15 MB；之后检测时更新到期的，关闭后重新启用时立即下载。先经代理，失败再直连 | 首次检测时下载，全部约 15 MB；之后检测时更新到期的，重新启用时立即下载。先经代理，失败再直连 | probe/settings.go:83 |
| RPKI 需复核只说明路由与授权记录不符，不代表恶意。 | RPKI 需复核不代表恶意。 | probe/exit.go:778 |
| 有效观测 | 仅当有效次数大于 0 且小于总次数时显示「有效观测 %d / %d」，否则标签和值一起隐藏 | probe/more.go:207 |
| 没有比对 | 仅当已有出口地址（family 不为空）时追加；检测前的明细只写「未下载」「更新失败（…）」等名单自身的状态 | probe/lists.go:153 |

## T22 设置（一）

| 原文 | 改成 | 位置 |
|---|---|---|
| 常规 | 删 | general.go:31、phone_general.go:143（分组标题） |
| 代理\|设置 | 删 | proxy_tun.go:23（分组标题） |
| TUN 模式 | 删 | proxy_tun.go:76（分组标题） |
| 嗅探 | 删 | sniffer.go:121、191（分组标题） |
| 内核 | 删 | phone_general.go:208（分组标题） |
| 登录 Windows 时自动启动 Lanflow 后台服务 | 删 | general.go:43 |
| 通过任务计划程序以管理员权限开机启动，无需每次确认 UAC | 以管理员权限启动，无需每次确认 UAC | general.go:41 |
| 启动时请求管理员权限，用于安装和使用 TUN 模式及管理内核 | 用于 TUN 模式和管理内核 | general.go:48 |
| 当前已以管理员身份运行；开启后每次启动均请求管理员权限 | 当前已以管理员身份运行 | general.go:50 |
| 已开启「默认使用管理员启动」。是否立即以管理员身份重新启动 Lanflow，使管理员权限和开机启动配置生效？ | 重启后，管理员权限和开机启动设置才会生效。 | general.go:60（对话框正文） |
| 当前以普通用户身份运行，以管理员身份重启后生效。 | 当前不是管理员身份，重启后生效。 | general.go:65 |
| 显示「抓包」页，可按域名或程序解密 HTTPS 请求；关闭时同时停止解密 | 显示「抓包」页；关闭时停止解密 | general.go:85、phone_general.go:148 |
| 在任何应用中按下即可触发；留空即关闭 | 删 | general.go:94 |
| 已关闭；点击右侧并按下组合键来设置 | 点击右侧后按下组合键 | hotkey.go:40 |
| 为其他动作设置组合键 | 删 | hotkey.go:62 |
| 「%s」的快捷键已关闭 | 删 | hotkey.go:168 |
| 「%s」的快捷键已改为 %s | 删 | hotkey.go:170 |
| 全局快捷键已关闭 | 删 | hotkey.go:173 |
| 全局快捷键已改为 %s | 删 | hotkey.go:175 |
| 图标旁显示的内容；全部关闭时只显示图标 | 删 | menubar.go:25 |
| 图标旁显示最近 8 秒的流量 | 最近 8 秒的流量 | menubar.go:34 |
| 主策略组正在使用的节点 | 主代理组的节点 | menubar.go:35 |
| 设置、覆写与自定义规则保存为 lanflow.yaml；导入会按文件内容应用 | 含覆写和自定义规则；导入后立即应用 | general.go:103、phone_general.go:154 |
| 把日志、运行时配置和网络状态打包成 ZIP，便于排查问题；节点地址、密码和订阅令牌已去除 | 含日志、运行时配置和网络状态；节点地址、密码和订阅令牌已去除 | general.go:113、phone_general.go:163 |
| 觉得好用欢迎点个 Star，也可在那里关注新版本 | 删 | phone_general.go:194（feedback.go:43 同文） |
| HTTP 和 SOCKS5 共用此端口 | HTTP 和 SOCKS5 共用 | general.go:164、phone.go:260 |
| 1–65535；HTTP 和 SOCKS5 共用此端口 | 1–65535 | phone.go:261（编辑页说明） |
| 经节点访问 www.cloudflare.com/cdn-cgi/trace，确定真实出口位置 | 经节点访问 www.cloudflare.com | proxy_tun.go:57 |
| 每行一个：域名、IP 或网段。系统代理开启时，这些地址直接连接。 | 每行一个：域名、IP 或网段。只对系统代理生效。 | proxy_tun.go:127 |
| 代理页、代理组和菜单栏的测速都用这里的地址和超时 | 删 | delay.go:34 |
| 代理页、代理组和托盘菜单的测速都用这里的地址和超时 | 删 | delay.go:36 |
| 代理页和代理组的测速都用这里的地址和超时 | 删 | delay.go:39 |
| 节点经代理访问该地址，默认 www.gstatic.com/generate_204 | 默认 www.gstatic.com/generate_204 | delay.go:50、phone.go:273 |
| 毫秒，%d–%d；超过即显示为超时 | 毫秒，%d–%d | delay.go:68、phone.go:281 |
| 切换后立即断开经过该代理组的连接，让它们改走新节点 | 断开走该代理组的连接，让它们改走新节点 | delay.go:44、86 |
| 连接到某个 Wi-Fi 时自动切换到对应的订阅 | 删 | wifi.go:32、phone.go:294 |
| 当前 Wi-Fi 名称不可用：macOS 需要定位权限才能读取 Wi-Fi 名称（系统设置 › 隐私与安全性 › 定位服务） | 读取当前 Wi-Fi 名称需要定位权限（系统设置 › 隐私与安全性 › 定位服务） | wifi.go:64 |
| 当前 Wi-Fi 名称不可用：Windows 11 需要开启定位权限才能读取 Wi-Fi 名称（设置 › 隐私和安全性 › 位置） | Windows 11 读取当前 Wi-Fi 名称需要定位权限（设置 › 隐私和安全性 › 位置） | wifi.go:68 |
| 连接到没有规则的 Wi-Fi 时使用的订阅；有线或无法读取名称的网络不切换 | 没有规则的 Wi-Fi；有线或读不到名称的网络不切换 | wifi.go:105、phone.go:319 |
| 已删除 Wi-Fi「%s」的规则 | 删 | wifi.go:54、phone.go:376、387 |
| 连接 Wi-Fi「%s」时将切换到「%s」 | 删 | wifi.go:136 |
| 连接 Wi-Fi「%s」时切换到 | 切换到 | phone.go:359 |
| 读不到当前 Wi-Fi 的名称时，请手动填写。 | 删 | phone.go:422 |
| 通过虚拟网卡接管系统全部流量，包括不遵守系统代理的终端与应用 | 删 | proxy_tun.go:76（分组说明） |
| 接管所有应用的流量，包括不遵守系统代理的程序 | 接管所有应用的流量 | proxy_tun.go:82 |
| 一般保持 mixed；兼容性问题时可改为 system 或 gvisor；mips 是内核新的用户态协议栈，内核低于 v1.19.31 时按 mixed 运行 | 一般保持 mixed，有兼容问题时改用 system 或 gvisor；mips 需要内核 v1.19.31 或更高 | proxy_tun.go:96 |
| 开启 TUN 时把系统 DNS 指向 223.5.5.5，让 DNS 查询经过 Lanflow；关闭 TUN 或退出时恢复原设置 | 开启 TUN 时改为 223.5.5.5，关闭 TUN 或退出时恢复 | proxy_tun.go:101 |
| 进阶 TUN 参数 | 删 | proxy_tun.go:111（分组标题） |
| 在「高级」分栏中配置精细的虚拟网卡参数 | 删 | proxy_tun.go:112 |
| 检测到深信服 aTrust 时，内网网段和域名直接连接、不进入 TUN，系统代理也绕过它们 | 检测到 aTrust 时，内网网段和域名直接连接 | atrust.go:134 |
| 每行一项。这些列表叠加在自动检测的结果之上；Lanflow 不内置任何公司的地址，留空即不生效。「复制参考配置」里有每一项的说明。 | 每行一项，叠加在自动检测的结果之上。 | atrust.go:181 |
| 内网域名后缀：直接连接、不分配 fake-ip、不嗅探，由公司 DNS 解析 | 域名后缀；直接连接，由公司 DNS 解析 | atrust.go:187 |
| 读取 Lanflow 的 YAML/JSON 或 JavaScript 覆写脚本（如 atrust-coexist.js），填入表单后再保存 | 删 | atrust.go:208（按钮提示） |
| 参考配置已复制，粘贴到文本编辑器即可查看每一项的说明 | 参考配置已复制 | atrust.go:216 |
| 检测到 Tailscale 时，tailnet 地址和 MagicDNS 域名直接经 Tailscale 访问、不进入 TUN，系统代理也绕过它们 | 检测到 Tailscale 时，tailnet 地址和 MagicDNS 域名直接经 Tailscale 访问 | tailscale.go:96 |
| 每行一项，叠加在自动检测的结果之上。tailnet 网段（100.64.0.0/10、fd7a:115c:a1e0::/48）和 MagicDNS 无需填写；这里只补充检测不到的拆分 DNS 域名和子网路由。 | 每行一项，只填检测不到的拆分 DNS 域名和子网路由；tailnet 网段和 MagicDNS 无需填写。 | tailscale.go:132 |
| 经 Tailscale 访问的域名后缀（如 tailnet 后缀、拆分 DNS 域名）：不分配 fake-ip、不嗅探，由下方 DNS 或 MagicDNS 解析 | 经 Tailscale 访问的域名后缀，由下方 DNS 或 MagicDNS 解析 | tailscale.go:136 |
| 经 Tailscale 访问的网段：不进入 TUN，直接交给 Tailscale；含系统 DNS 的网段会留在 TUN 内 | 经 Tailscale 访问的网段；含系统 DNS 的网段会留在 TUN 内 | tailscale.go:140 |
| 由 Lanflow 的内核加入 tailnet，无需运行 Tailscale App；只有经过 Lanflow 的流量能访问 tailnet | 无需运行 Tailscale App；只有经过 Lanflow 的流量能访问 tailnet | tailscale_builtin.go:86 |
| Lanflow 的内核自己作为设备加入 tailnet，不用再运行 Tailscale App。局限：只有经过 Lanflow 的流量（TUN、系统代理、设置了代理的应用）能访问 tailnet；本机不会以自己的身份成为 tailnet 节点，别的设备无法经 tailnet 访问本机的服务（SSH、文件共享），Taildrop 和 Tailscale SSH 不可用；退出 Lanflow 即断开 tailnet。检测到 Tailscale App 运行时内置节点会暂停。 | 只有经过 Lanflow 的流量能访问 tailnet；别的设备无法经 tailnet 访问本机，Taildrop 和 Tailscale SSH 不可用。退出 Lanflow 即断开；Tailscale App 运行时内置节点会暂停。 | tailscale_builtin.go:156 |
| 未登录：点「登录…」在浏览器中把这台设备加入 tailnet | 未登录 | tailscale_builtin.go:63 |
| 要经 tailnet 访问的网段和拆分 DNS 域名请填在「Tailscale 兼容 › 配置…」中，两种模式共用 | 网段和拆分 DNS 域名在「Tailscale 兼容 › 配置…」中填写 | tailscale_builtin.go:183 |
| 可选：在 Tailscale 管理后台生成，填写后无需在浏览器登录；保存在系统钥匙串中。已登录的设备会忽略它 | 可选，代替浏览器登录；在 Tailscale 管理后台生成，保存在系统钥匙串中。已登录时不生效 | tailscale_builtin.go:189 |
| 可选：在 Tailscale 管理后台生成，填写后无需在浏览器登录；保存在系统凭据管理器中。已登录的设备会忽略它 | 可选，代替浏览器登录；在 Tailscale 管理后台生成，保存在系统凭据管理器中。已登录时不生效 | tailscale_builtin.go:194 |
| 内置节点会换用新的状态目录、重新登录（或使用 auth key）；原来的设备仍留在 tailnet 管理后台中，可以在那里删除。 | 再次使用需要重新登录。原来的设备仍留在 tailnet 管理后台，可在那里删除。 | tailscale_builtin.go:231（对话框正文） |
| 正在使用订阅「%s」中的 DNS 设置，以下内容只读。如需修改，请切换到「由 Lanflow 接管」。 | 以下内容只读，来自订阅「%s」。 | dns.go:123 |
| 订阅「%s」中没有 DNS 设置，内核使用 Mihomo 的默认值：不启用内置 DNS 服务器，由系统解析器解析域名。以下内容只读。如需修改，请切换到「由 Lanflow 接管」。 | 订阅「%s」没有 DNS 设置，域名由系统解析。以下内容只读。 | dns.go:126 |
| 该订阅没有启用内置 DNS（dns.enable 为 false），内核直接用系统解析器解析域名。 | 该订阅没有启用内置 DNS，域名由系统解析。 | dns.go:128 |
| 接管后，以下设置整体替换订阅中的 dns 段 | 以下设置整体替换订阅中的 DNS 设置 | dns.go:171、238 |
| 只用于解析节点服务器地址（proxy-server-nameserver） | 只用于解析节点服务器地址 | dns.go:184、264 |
| 走直连的域名使用的服务器；system 表示系统 DNS（direct-nameserver） | 每行一个；system 表示系统 DNS | dns.go:185、265 |
| DNS 请求本身也按规则选择直连或代理（respect-rules） | DNS 请求也按规则走直连或代理 | dns.go:186、266 |
| 域名或规则集 → 服务器（nameserver-policy） | 域名或规则集 → 服务器 | dns.go:191、268 |
| DNS 设置已应用 | 删 | dns.go:116 |
| 从 HTTP、TLS、QUIC 流量中读出真实域名，让按域名的规则对直接用 IP 连接的应用也生效。立即生效 | 从流量中读出域名，让域名规则对直接用 IP 连接的应用也生效 | sniffer.go:122、192 |
| 正在使用订阅「%s」中的嗅探设置，以下内容只读。如需修改，请切换到「由 Lanflow 接管」。 | 以下内容只读，来自订阅「%s」。 | sniffer.go:139、204 |
| 订阅「%s」中没有嗅探设置，内核使用 Mihomo 的默认值（不嗅探任何协议）。以下内容只读。如需修改，请切换到「由 Lanflow 接管」。 | 订阅「%s」没有嗅探设置，不会嗅探任何协议。以下内容只读。 | sniffer.go:141、206 |
| 按嗅探到的域名重新解析并连接（override-destination） | 按嗅探到的域名重新解析并连接 | sniffer.go:161、228 |
| 对没有域名的连接也尝试嗅探（parse-pure-ip） | 删 | sniffer.go:164、229 |
| 每行一个，+. 表示包含所有子域名（force-domain） | 每行一个，+. 表示包含所有子域名 | sniffer.go:167、230 |
| 每行一个（skip-domain） | 每行一个 | sniffer.go:168、231 |
| IP 或网段，每行一个（skip-dst-address） | IP 或网段，每行一个 | sniffer.go:169、232 |
| 嗅探设置已应用 | 删 | sniffer.go:95 |
| 有未应用的更改。应用时会重新生成配置、校验，并让内核重新加载。 | 有未应用的更改，应用时内核会重新加载。 | page.go:511、532、549 |
| 你在「%s」中的修改还没有应用，切换分栏将丢弃这些修改。 | 「%s」中的修改会丢失。 | page.go:306（对话框正文） |
| 这些选项对应 Mihomo 配置里的同名字段，留空即使用内核默认值；应用后会重新生成配置，大多数需要内核重新加载。 | 留空即使用内核默认值。 | advanced.go:233 |
| 高级设置已应用 | 删 | advanced.go:219 |
| 额外的纯 HTTP 代理端口（port）；留空则只用代理端口 | 留空则只用代理端口 | advanced.go:237 |
| 额外的纯 SOCKS5 代理端口（socks-port） | 删 | advanced.go:238 |
| 允许局域网连接时，只有这些网段可以使用代理，每行一个（lan-allowed-ips） | 只有这些网段可以使用代理，每行一个 | advanced.go:240 |
| 这些网段不能使用代理，每行一个（lan-disallowed-ips） | 每行一个网段 | advanced.go:241 |
| 每行一个 用户名:密码；设置后 HTTP 和 SOCKS5 入口都要求登录（authentication） | 每行一个 用户名:密码 | advanced.go:243 |
| 来自这些网段的连接不需要认证，例如 127.0.0.1/32（skip-auth-prefixes） | 每行一个网段，例如 127.0.0.1/32 | advanced.go:244 |
| 系统代理改为自动配置脚本：Lanflow 在本机提供 PAC 文件，「不走代理的地址」由应用自行直连，其余经代理 | 系统代理改用自动配置脚本 | advanced.go:352 |
| PAC 中把 .cn 和常见国内网站设为直连，不经过内核 | .cn 和常见国内网站不经过内核 | advanced.go:355 |
| 应用后系统代理会立即切换到新的方式。 | 删 | advanced.go:360 |
| 仅在 TUN 模式下生效 | 只在 TUN 模式未开启时显示 | advanced.go:368 |
| 解析 AAAA 记录并允许经 IPv6 连接（ipv6） | 删 | advanced.go:256 |
| 测速结果扣除握手时间，不同协议的节点更可比（unified-delay） | 测速结果扣除握手时间，不同协议的节点更可比 | advanced.go:257 |
| 域名有多个 IP 时同时尝试，用最快的一个（tcp-concurrent） | 同时连接多个地址，用最快的 | advanced.go:258 |
| 查找连接所属的进程，供 PROCESS 规则和连接页使用；关闭可省资源（find-process-mode） | 供进程规则和连接页使用；关闭可省资源 | advanced.go:262 |
| 秒；留空用内核默认值（keep-alive-interval） | 秒 | advanced.go:266 |
| 秒；空闲多久后开始发送保活（keep-alive-idle） | 秒；空闲多久后开始发送保活 | advanced.go:267 |
| 部分网络下可减少无效流量（disable-keep-alive） | 部分网络下可减少无效流量 | advanced.go:268 |
| 内核的出站流量绑定到这个网卡，例如 en0；留空自动选择（interface-name） | 例如 en0；留空自动选择 | advanced.go:270 |
| 内核的出站流量绑定到这个网卡；留空自动选择（interface-name） | 留空自动选择 | advanced.go:273 |
| 内核的出站流量绑定到这个网卡，例如 eth0 或 wlan0；留空自动选择（interface-name） | 例如 eth0 或 wlan0；留空自动选择 | advanced.go:275 |
| 内核的出站流量绑定到这个网卡，例如 WLAN；留空自动选择（interface-name） | 例如 WLAN；留空自动选择 | advanced.go:277 |
| 省内存模式启动更快、占用更少（geodata-loader） | 省内存模式启动更快、占用更少 | advanced.go:283 |
| 下载规则集和地理数据库时不带 ETag 校验（etag-support） | 下载规则集和地理数据库时不带 ETag 校验 | advanced.go:286 |
| 重启后 Fake-IP 与域名的对应关系不变（profile.store-fake-ip） | 重启后 Fake-IP 与域名的对应关系不变 | advanced.go:287 |
| 内核下载规则集、地理数据库时使用的 UA（global-ua） | 用于下载规则集和地理数据库 | advanced.go:288 |
| 作用于当前生效的 DNS 设置，无论跟随订阅还是由 Lanflow 接管 | 跟随订阅时也生效 | advanced.go:290 |
| 让内核在本机提供 DNS 服务，例如 127.0.0.1:1053（listen） | 在本机提供 DNS 服务，例如 127.0.0.1:1053 | advanced.go:292 |
| DoH 服务器支持时用 HTTP/3 查询（prefer-h3） | DoH 服务器支持时用 HTTP/3 查询 | advanced.go:294 |
| ARC 命中率更高，占用稍多（cache-algorithm） | ARC 命中率更高，占用稍多 | advanced.go:297 |
| 用来解析其他 DNS 服务器域名的纯 IP 服务器，每行一个（default-nameserver） | 用来解析其他 DNS 服务器的域名；每行一个，地址里只能用 IP，不能用域名 | advanced.go:300 |
| 与上游并发查询，命中下面的过滤条件时采用备用结果，每行一个（fallback） | 与上游同时查询，命中下面的过滤条件时采用；每行一个 | advanced.go:301 |
| 上游返回的 IP 不属于下方国家时改用备用结果（fallback-filter.geoip） | 上游返回的 IP 不属于所填国家时改用备用结果 | advanced.go:303、308 |
| 上游结果落在这些网段时改用备用结果，每行一个（fallback-filter.ipcidr） | 上游结果落在这些网段时改用备用结果，每行一个 | advanced.go:315 |
| 这些域名总是采用备用结果，每行一个（fallback-filter.domain） | 这些域名总是采用备用结果，每行一个 | advanced.go:316 |
| 默认对 Fake-IP 或 DNS 映射到的连接总是嗅探；关闭后只按端口列表嗅探（force-dns-mapping） | 开启后只按端口列表嗅探，不再总是嗅探 Fake-IP 和 DNS 映射到的连接 | advanced.go:319 |
| 阻止绕过 TUN 的流量，防止泄漏；个别局域网设备可能无法访问（strict-route） | 阻止绕过 TUN 的流量；个别局域网设备可能无法访问 | advanced.go:369 |
| TUN 网卡的最大传输单元，576–65535；留空用内核默认值 | 最大传输单元，576–65535 | advanced.go:372 |
| UDP 使用对端无关的映射，改善游戏和 P2P 的 NAT 类型（endpoint-independent-nat） | 改善游戏和 P2P 的 NAT 类型 | advanced.go:373 |
| 设置后只有这些网段进入 TUN，每行一个（route-address） | 每行一个网段 | advanced.go:376 |
| 这些网段绕过 TUN，每行一个；与 aTrust 兼容加入的网段合并（route-exclude-address） | 每行一个；与 aTrust 兼容加入的网段合并 | advanced.go:377 |
| 截获到这些地址的 DNS 查询，每行一个；留空为 any:53 和 tcp://any:53（dns-hijack） | 截获发往这些地址的 DNS 查询，每行一个；留空为 any:53 和 tcp://any:53 | advanced.go:378 |
| 自动：Windows 同 hijack，macOS 同不接管；native 由内核把系统 DNS 指向 TUN；hijack 在此基础上，开启严格路由时还会拦截发往其他 DNS 的查询（仅 Windows）（dns-mode） | Windows 显示「自动即 Hijack。Native 把系统 DNS 指向 TUN；Hijack 在开启严格路由时还会拦截发往其他 DNS 的查询」；macOS 显示「自动即不接管。Native 把系统 DNS 指向 TUN」 | advanced.go:381 |
| TUN 网卡的名称；留空用 Lanflow 固定的名称（device） | 删 | advanced.go:400 |
| 每行一个网卡名（include-interface） | 每行一个网卡名 | advanced.go:401 |
| 每行一个网卡名（exclude-interface） | 每行一个网卡名 | advanced.go:402 |
| 每行一个进程名或完整路径（例如 WeChat.exe），这些应用的流量将直接连接，绕过代理（PROCESS-NAME / PROCESS-PATH） | 每行一个进程名或完整路径，例如 WeChat.exe；流量直接连接 | advanced.go:403 |
| 对应 geodata-mode。一般保持 MMDB；订阅规则依赖 DAT 特有的分类时再改为 DAT | 一般保持 MMDB；订阅规则依赖 DAT 特有的分类时再改为 DAT | phone_general.go:265 |
| 应用内置一份初始数据库，首次启动无需下载 | 删 | phone_general.go:272 |
| 由内核按间隔下载（geo-auto-update） | 删 | phone_general.go:277 |
| Claude 等 agent 可以通过 lanflow mcp 或 lanflow ctl 查看和管理 Lanflow；修改配置前会先请你授权，并记入审计日志 | 接入后 agent 可以查看状态和设置；修改前会先请你授权，并记入审计日志 | agents.go:22（分组说明） |
| 复制后粘贴到 Claude Desktop 的 claude_desktop_config.json 或项目的 .mcp.json；也可以复制 claude mcp add 命令在终端运行 | 粘贴到 Claude Desktop 的 claude_desktop_config.json 或项目的 .mcp.json | agents.go:23 |
| 还没有 agent 请求过修改配置 | 删 | agents.go:36 |
| 已撤销「%s」的授权 | 删 | agents.go:63 |
| 规则匹配用到的地理数据库 | 删 | settings/kernel_geo.go:168、phone_general.go:240 |
| IP → 国家（DAT 格式）。选择 DAT 时用于 GEOIP 规则 | IP → 国家，DAT 格式 | settings/kernel_geo.go:163、phone_general.go:235 |
| IP → 国家（MaxMind 格式）。默认用于 GEOIP 规则 | IP → 国家，MaxMind 格式 | settings/kernel_geo.go:165、phone_general.go:237 |
| 对应 geodata-mode。一般保持 MMDB；订阅规则依赖 DAT 特有的分类时再改为 DAT | 一般保持 MMDB；订阅规则用到 DAT 特有的分类时再改 | settings/kernel_geo.go:184、phone_general.go:265 |
| 由内核按间隔下载（geo-auto-update） | 删 | settings/kernel_geo.go:194、phone_general.go:277 |
| 应用内置一份初始数据库，首次启动无需下载 | 删 | settings/kernel_geo.go:224、phone_general.go:272 |

## T23 设置（二）

| 原文 | 改成 | 位置 |
|---|---|---|
| 觉得好用欢迎点个 Star，也可在那里关注新版本 | 删 | phone_general.go:194（feedback.go:43 同文） |
| 覆写用 YAML 或 JavaScript 修改订阅配置，订阅更新后依然有效。列表中的覆写按顺序应用：全局的作用于所有订阅，其余由各订阅自行选择。 | 仅当：覆写列表为空时显示，并缩短为「用 YAML 或 JavaScript 修改订阅配置，订阅更新后仍有效」 | settings/override.go:98、override_phone.go:23 |
| 写法： | 删 | settings/override.go:100、override_phone.go:25（整行写法说明一起删；override_editor.go:148-152 编辑器里的保留） |
|  追加到后面。保存前会完整校验，失败不会影响当前配置。 | 删 | settings/override.go:106、override_phone.go:31 |
| 按从上到下的顺序应用 | 仅当：有两条以上覆写时显示 | settings/override.go:109、override_phone.go:40 |
| 每个订阅可以额外选择要应用的覆写；全局覆写始终应用 | 删 | settings/override.go:125、override_phone.go:83 |
| 订阅 → 订阅覆写 → 全局覆写 → Lanflow 设置，最终交给内核的配置，每段标注来源 | 最终交给内核的配置 | settings/override.go:153、override_phone.go:105 |
| 最终交给内核的配置（只读）。右侧灰字标注每段的来源。 | 删 | settings/runtime_config.go:77 |
| 下载链接指向的 YAML 或脚本作为一条覆写；之后可在它的菜单中「更新」。 | 支持 YAML 和 JavaScript 文件的链接。 | settings/override.go:380 |
| 下载链接指向的 YAML 或脚本作为一条覆写；之后可在它的页面中「更新」。 | 支持 YAML 和 JavaScript 文件的链接。 | settings/override_phone.go:262、298 |
| 创建后打开它的编辑器，可选择 YAML 或脚本。 | 删 | settings/override_phone.go:67 |
| 勾选的覆写按列表顺序应用于这个订阅；全局覆写始终应用。 | 删 | settings/override.go:405、override_phone.go:365 |
| main(config, profileName) 读取当前配置，返回修改后的配置 | 删 | settings/override_editor.go:143 |
| 覆写内容已修改但尚未保存。 | 删 | settings/override_editor.go:210 |
| 使用它的订阅会重新生成配置。此操作无法撤销。 | 删 | settings/override.go:240、override_phone.go:203、214 |
| 已重命名 | 删 | settings/override.go:356、override_phone.go:126 |
| 应用自带的内核 | 删 | settings/cores.go:101 |
| 随应用安装 | 删 | settings/cores.go:182 |
| 已安装的内核版本 | 删 | settings/kernel_geo.go:37 |
| 每天检查一次所选通道有没有新内核；发现新版本时提醒，不会自行切换，除非打开自动安装 | 删 | settings/cores.go:260 |
| 应用设置里的「自动检查更新」关闭时，内核也不会自动检查 | 仅当：应用的「自动检查更新」关闭时显示「应用的自动检查更新已关闭，内核也不会检查」；其他时候显示「每天一次」 | settings/cores.go:261 |
| 预发布（Alpha）跟随最新提交，功能更新但可能不稳定 | 预发布随最新提交构建，可能不稳定 | settings/cores.go:266 |
| 下载、校验并切换到新版本；旧版本保留在列表中 | 装好后自动切换，保留旧版本 | settings/cores.go:278 |
| 预发布版本按最新提交构建，版本号是提交哈希；适合想第一时间用上新功能的用户。 | 预发布随最新提交构建，可能不稳定；版本号是提交哈希。 | settings/cores.go:334 |
| 内核文件会从磁盘删除；需要时可以重新安装。 | 需要时可以重新安装。 | settings/cores.go:203 |
| 已安装权限组件：切换后需要重新登记新内核，期间会请求一次管理员权限；内核会以同样的配置立即重新启动，系统代理保持不变。 | 会请求一次管理员权限，然后重新启动内核；系统代理保持不变。 | settings/cores.go:240 |
| 已安装权限组件：更新后需要重新登记新内核，期间会请求一次管理员权限；内核会在更新完成后重新启动。 | 会请求一次管理员权限；更新完成后内核重新启动。 | settings/kernel.go:34 |
| 有新版本 %s，当前为 %s。点击「更新」安装 | 删 | settings/kernel_geo.go:107 |
| 选择一个 Mihomo 可执行文件；留空则使用内置内核。 | 删 | settings/kernel_geo.go:123 |
| 规则匹配用到的地理数据库 | 删 | settings/kernel_geo.go:168、phone_general.go:240 |
| IP → 国家（DAT 格式）。选择 DAT 时用于 GEOIP 规则 | IP → 国家，DAT 格式 | settings/kernel_geo.go:163、phone_general.go:235 |
| IP → 国家（MaxMind 格式）。默认用于 GEOIP 规则 | IP → 国家，MaxMind 格式 | settings/kernel_geo.go:165、phone_general.go:237 |
| 对应 geodata-mode。一般保持 MMDB；订阅规则依赖 DAT 特有的分类时再改为 DAT | 一般保持 MMDB；订阅规则用到 DAT 特有的分类时再改 | settings/kernel_geo.go:184、phone_general.go:265 |
| 由内核按间隔下载（geo-auto-update） | 删 | settings/kernel_geo.go:194、phone_general.go:277 |
| 应用内置一份初始数据库，首次启动无需下载 | 删 | settings/kernel_geo.go:224、phone_general.go:272 |
| 用于下载内核和地理数据库；改动后，地理数据库的镜像在下次重新加载配置时生效 | 用于下载内核和地理数据库；后者在下次重新加载配置时生效 | settings/mirror.go:48、134 |
| 直连访问每个镜像站，看哪一个最快 | 会直连访问每个镜像站 | settings/mirror.go:90、162 |
| 已关闭下载镜像，直连 GitHub | 删 | settings/mirror.go:216 |
| 下载镜像已改为 %s | 删 | settings/mirror.go:218 |
| 导出常规、代理、DNS、嗅探与内核设置，以及覆写、链式代理和自定义规则。内核文件路径不会导出。 | 包含设置、覆写、链式代理和自定义规则，不含内核文件路径。 | settings/kernel.go:54、79 |
| 选择之前用「导出…」保存的 lanflow.yaml（或旧版本导出的 JSON 文件）。导入会应用其中的设置、覆写、手动节点、链式代理和自定义规则。 | 选择 lanflow.yaml 或旧版本导出的 JSON。其中的设置、覆写、手动节点、链式代理和自定义规则会应用到本机。 | settings/kernel.go:136 |
| 把设置、规则和订阅存进会同步的文件夹，多台设备保持一致 | 同步设置、规则和订阅 | settings/configsync.go:56 |
| 把设置、覆写、自定义规则和订阅保存为 lanflow.yaml，放进会同步的文件夹，在多台设备间保持一致；订阅链接留在本机的安全存储中 | 同步设置、覆写、自定义规则和订阅。未开「用口令加密链接」时再加一句「订阅链接留在本机的安全存储中」 | settings/configsync.go:189 |
| 关闭时设置只保存在本机 | 删 | settings/configsync.go:70、194 |
| 没有找到 iCloud 云盘；可以选择 OneDrive、坚果云等同步盘里的文件夹 | 仅当：同步位置为「关闭」且没有 iCloud 云盘时显示 | settings/configsync.go:73 |
| 关闭时设置只保存在本机；安装 iCloud for Windows 后可直接同步 iCloud 云盘，也可选择 OneDrive 等文件夹 | 仅当：同步位置为「关闭」时显示「安装 iCloud for Windows 后可选 iCloud 云盘，也可选择 OneDrive 等文件夹」 | settings/configsync.go:75 |
| 订阅链接留在钥匙串中 | 仅当：未开「用口令加密链接」时显示；同步关闭时也显示 | settings/configsync.go:77 |
| 订阅链接留在凭据管理器中 | 仅当：未开「用口令加密链接」时显示；同步关闭时也显示 | settings/configsync.go:79 |
| 不开启持续同步，直接从 iCloud 云盘或其他设备导出的 lanflow.yaml 导入本机 | 只导入一次 lanflow.yaml，不开启同步 | settings/configsync.go:100 |
| 检测到 iCloud 云盘中已有 lanflow.yaml，可直接导入本机，或选择其他同步文件导入 | iCloud 云盘中已有 lanflow.yaml | settings/configsync.go:102 |
| 配置改动时自动写入同步文件，并实时加载其他设备的修改 | 其他设备的修改也会自动载入 | settings/configsync.go:122、221 |
| 已关闭自动同步，仅在手动点击上传或拉取时读写同步文件 | 删 | settings/configsync.go:124、223 |
| 已开启自动同步 | 删 | settings/configsync.go:514 |
| 已切换为手动同步 | 删 | settings/configsync.go:516 |
| 文件夹里的 lanflow.yaml 与本机配置不同，可能来自另一台设备。请选择保留哪一份： | lanflow.yaml 与本机配置不同，请选择保留哪一份： | settings/configsync.go:264、620 |
| · 使用文件中的配置：校验通过后加载到本机，替换本机的设置、覆写、自定义规则和订阅（TUN、内核路径等本机项不变）。 | · 使用文件中的配置：替换本机的设置、覆写、自定义规则和订阅，TUN、内核路径等本机项不变。 | settings/configsync.go:265、621 |
| · 用本机配置覆盖文件：原文件先备份到数据目录的 sync-backups 文件夹，再写入本机配置。 | · 用本机配置覆盖文件：原文件备份到数据目录的 sync-backups 文件夹。 | settings/configsync.go:266、622 |
| 同步文件中待确认的改动不会被加载；原文件先备份到数据目录的 sync-backups 文件夹，再写入本机配置。 | 同步文件中待确认的改动不会被加载；原文件备份到数据目录的 sync-backups 文件夹。 | settings/configsync.go:379 |
| 发现冲突副本「%s」：两台设备同时修改了配置。请选择保留哪一个，另一个会移到备份文件夹。 | 冲突副本「%s」：两台设备同时修改了配置。未保留的会移到备份文件夹。 | settings/configsync.go:418 |
| 选择 iCloud 云盘、OneDrive、坚果云、Dropbox 等同步盘里的文件夹；Lanflow 会在其中保存 lanflow.yaml。 | 选择 OneDrive、坚果云等同步盘里的文件夹，lanflow.yaml 会保存在其中。 | settings/configsync.go:588 |
| 文件内容与本机配置一致，没有差异。 | 没有差异 | settings/configsync.go:731 |
| 把订阅链接和 WebDAV 密码用口令加密后写进同步文件，其他设备（包括 Windows）输入同一口令即可取回。口令本身不保存；丢失口令后，文件中的链接无法恢复，只能在各设备上重新输入。 | 其他设备输入同一口令即可取回订阅链接和 WebDAV 密码。口令丢失后无法恢复，只能在各设备上重新输入。 | settings/syncpass.go:149（已加密时） |
| 关闭时同步文件只写钥匙串引用，另一台设备需要重新输入订阅链接。开启后，链接和 WebDAV 密码用口令加密写进文件；口令丢失后无法恢复这些链接。 | 把订阅链接和 WebDAV 密码加密写进同步文件，其他设备输入口令即可取回；口令丢失后无法恢复。 | settings/syncpass.go:152 |
| 关闭时同步文件只写凭据引用，另一台设备需要重新输入订阅链接。开启后，链接和 WebDAV 密码用口令加密写进文件；口令丢失后无法恢复这些链接。 | 把订阅链接和 WebDAV 密码加密写进同步文件，其他设备输入口令即可取回；口令丢失后无法恢复。 | settings/syncpass.go:154 |
| 订阅链接和 WebDAV 密码会用这个口令加密后写进同步文件。其他设备开启同步后输入同一口令即可取回。 | 其他设备开启同步后，输入同一口令即可取回订阅链接和 WebDAV 密码。 | settings/syncpass.go:69 |
| 所有链接会用新口令重新加密并写回同步文件；其他设备读到新文件后，需要输入新口令。 | 修改后，其他设备需要输入新口令。 | settings/syncpass.go:72 |
| 口令不会保存在任何地方，Lanflow 也无法找回。口令丢失后，同步文件中的链接无法恢复，只能在各设备上重新输入。同步文件放在第三方云盘上，请使用足够长、不与其他服务共用的口令（至少 8 个字符）。 | 口令丢失后无法找回，同步文件中的链接只能在各设备上重新输入。同步文件放在第三方云盘上，请使用足够长、不与其他服务共用的口令（至少 8 个字符）。 | settings/syncpass.go:108、343 |
| 输入在其他设备上设置的同步口令，以解锁同步文件中的订阅链接。口令正确后，链接存入本机的安全存储，之后启动无需再次输入。 | 输入在其他设备上设置的口令，解锁同步文件中的订阅链接。只需输入一次。 | settings/syncpass.go:77 |
| 输入在其他设备上设置的同步口令，以解锁同步文件中的订阅链接。口令正确后，链接存入本机钥匙串，之后启动无需再次输入。 | 输入在其他设备上设置的口令，解锁同步文件中的订阅链接。只需输入一次。 | settings/syncpass.go:79 |
| 输入在其他设备上设置的同步口令，以解锁同步文件中的订阅链接。口令正确后，链接存入本机凭据管理器，之后启动无需再次输入。 | 输入在其他设备上设置的口令，解锁同步文件中的订阅链接。只需输入一次。 | settings/syncpass.go:81 |
| 配置文件中的订阅链接或密码已用同步口令加密。输入同步口令即可解密并导入本机。 | 文件中的订阅链接或密码已用同步口令加密。 | settings/syncpass.go:86 |
| 同步文件改回只写钥匙串引用，加密的链接和 WebDAV 密码从文件中移除，本机钥匙串里的派生密钥也会删除。其他设备之后需要自己的钥匙串里有链接，否则要重新输入。 | 加密的链接和 WebDAV 密码会从同步文件中移除。还没有取回链接的设备，需要重新输入。 | settings/syncpass.go:162 |
| 同步文件改回只写凭据引用，加密的链接和 WebDAV 密码从文件中移除，本机凭据管理器里的派生密钥也会删除。其他设备之后需要自己的凭据存储里有链接，否则要重新输入。 | 加密的链接和 WebDAV 密码会从同步文件中移除。还没有取回链接的设备，需要重新输入。 | settings/syncpass.go:165 |
| 同步文件改回只写凭据引用，加密的链接和 WebDAV 密码从文件中移除，本机安全存储里的派生密钥也会删除。其他设备之后需要自己的凭据存储里有链接，否则要重新输入。 | 加密的链接和 WebDAV 密码会从同步文件中移除。还没有取回链接的设备，需要重新输入。 | settings/syncpass.go:169 |
| 已关闭口令加密；同步文件改回钥匙串引用 | 删 | settings/syncpass.go:163 |
| 已关闭口令加密；同步文件改回凭据引用 | 删 | settings/syncpass.go:166 |
| 本机钥匙串中由口令派生的密钥会被删除。本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。 | 本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。 | settings/syncpass.go:186 |
| 本机凭据管理器中由口令派生的密钥会被删除。本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。 | 本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。 | settings/syncpass.go:188 |
| 本机安全存储中由口令派生的密钥会被删除。本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。 | 本机已有的订阅链接保留；之后同步文件中新增或修改的链接，需要重新输入口令才能取回。 | settings/syncpass.go:191 |
| 已在本机保存由口令派生的密钥，启动时无需再次输入。修改口令后，其他设备需要输入新口令。 | 本机已解锁，启动时无需输入 | settings/syncpass.go:199 |
| 输入同步口令以解锁订阅链接（同步文件中有 %d 项加密的链接或密码，本机还不能读取）。 | 同步文件中有 %d 项加密的链接或密码，本机还不能读取 | settings/syncpass.go:222 |
| 同步口令已在另一台设备上修改。输入新口令以解锁订阅链接；在此之前，本机已有的链接照常使用。 | 口令已在另一台设备上修改；输入新口令前，本机已有的链接照常使用 | settings/syncpass.go:224 |
| 填写网盘的 WebDAV 地址和账号；每一项在离开输入框时保存。 | 删 | settings/backup.go:303 |
| WebDAV 地址，例如 https://dav.jianguoyun.com/dav/ | 例如 https://dav.jianguoyun.com/dav/ | settings/backup.go:84、305 |
| 备份成功后删除更早的备份 | 仅当：保留份数不是「全部保留」时显示 | settings/backup.go:130、366 |
| Lanflow 运行时按间隔自动备份 | 仅在 Lanflow 运行时备份 | settings/backup.go:141、376 |
| %d 份备份 | 删 | settings/backup.go:262、411 |
| 备份会从服务器上删除，此操作无法撤销。 | 此操作无法撤销。 | settings/backup.go:283、466 |
| 把本地文件订阅、聚合订阅和聚合模板加密后放进同步文件夹的 data 目录，其他设备开启同步后即可直接使用。写入前会先列出计划，由你逐项确认。 | 把本地文件订阅、聚合订阅和聚合模板加密后放进同步文件夹，供其他设备使用。 | settings/databundle.go:234 |
| 有 %d 项数据待同步 | %d 项 | settings/databundle.go:258 |
| 有 %d 项数据与其他设备冲突，需要你选择 | %d 项与其他设备冲突，需要你选择 | settings/databundle.go:260 |
| 把全部配置和订阅数据打包成一个 .lanflow 文件，可以在任意平台导入。默认用口令加密。 | 全部配置和订阅数据，可在任意平台导入 | settings/databundle.go:269 |
| 确认之前不会写入任何东西。会被覆盖的内容先备份到数据目录的 sync-backups 文件夹。 | 会被覆盖的内容先备份到数据目录的 sync-backups 文件夹。 | settings/databundle.go:504 |
| 把全部配置、本地文件订阅、聚合订阅和聚合模板打包成一个文件，可以在任意平台导入。导出口令只用于这个文件，与同步口令无关；口令不会保存，丢失后文件无法打开。 | 包含全部配置、本地文件订阅、聚合订阅和聚合模板。导出口令与同步口令无关，丢失后文件无法打开。 | settings/databundle.go:587 |
| 不加密时，文件里的订阅内容和节点凭据都是明文。 | 删 | settings/databundle.go:596 |
| 这个 .lanflow 文件已加密。输入导出时设置的口令即可打开。 | 删 | settings/databundle.go:618 |
| 这个文件已加密，输入导出时设置的口令。 | 删 | settings/databundle_phone.go:298 |
| 本地文件订阅、聚合订阅和聚合模板不在 lanflow.yaml 里；迁移后其他设备开启同步即可使用。内容已加密，需要先设置同步口令 | 仅当：同步已开启时显示「把本地文件订阅、聚合订阅和聚合模板加密后放进同步文件夹，供其他设备使用；需要先设置同步口令」 | settings/databundle_phone.go:141 |
| 选择用「导出数据包…」保存的 .lanflow 文件。导入前会先列出与本机的差异，由你确认。 | 选择 .lanflow 文件，应用前会列出与本机的差异。 | settings/databundle_phone.go:250 |
| 也可以在下面逐项选择；每个冲突都要选过才能确认 | 删 | settings/databundle_phone.go:346 |
| 把全部设置连同本地订阅、聚合订阅和聚合模板打包成一个 .lanflow 文件，可在任意平台导入。 | 包含全部设置、本地订阅、聚合订阅和聚合模板，可在任意平台导入。 | settings/databundle_phone.go:513 |
| 文件用这个口令加密；留空则以明文导出，数据包里的订阅内容和凭据不再受保护。 | 留空则以明文导出，任何拿到文件的人都能读取订阅内容和凭据。 | settings/databundle_phone.go:526 |
| 每天启动时自动检查一次 | 删 | settings/update.go:282、344 |
| 不会自动检查，可随时手动检查 | 删 | settings/update.go:284、346 |
| 每天启动时检查一次，有新版本时提示 | 每天启动时检查一次 | settings/update.go:329、400 |
| 这个构建没有更新源，无法自动更新 | 删 | settings/update.go:278 |
| 正在检查更新… | 删 | settings/update.go:376（只删手机端这行的说明，381 的按钮文字保留） |
| 控制哪些 Android 应用通过 VPN 隧道访问网络，支持一键自动选取 | 删 | settings/phone_android_ui.go:321 |
| 支持自动选取国内外应用、白名单与黑名单 | 删 | settings/phone_android_ui.go:322 |
| 分应用代理规则 | 分应用代理 | settings/phone_android_ui.go:322（行名） |
| 通知栏统计 | 删 | settings/phone_android_ui.go:330 |
| 在常驻 VPN 通知中显示代理与直连分流实时速度 | 分别显示代理和直连的速度 | settings/phone_android_ui.go:331 |
| 高频刷新实时统计与通知栏速度，响应最快但耗电略高 | 统计和通知栏速度刷新更快，耗电略高 | settings/phone_android_ui.go:105 |
| 降低后台轮询与通知栏刷新频率，减少唤醒以延长续航 | 统计和通知栏速度刷新更慢 | settings/phone_android_ui.go:107 |
| 自动平衡实时统计响应速度与后台电量消耗 | 删 | settings/phone_android_ui.go:109 |
| 启用部分唤醒锁防止息屏断流，可能增加电量消耗 | 防止息屏后断网，可能增加耗电 | settings/phone_android_ui.go:343 |
| 切换模式或已选应用后，若 VPN 正在运行将自动重建隧道使其生效 | 仅当：VPN 正在运行时显示「更改后会自动重建 VPN 隧道」 | settings/phone_android_ui.go:393 |
| 无需逐个翻找，自动识别并勾选常见国内/海外应用 | 删 | settings/phone_android_ui.go:408 |
| 在下方列表中同时显示系统预装应用 | 删 | settings/phone_android_ui.go:425 |
| 觉得好用欢迎点个 Star，也可在那里关注新版本 | 删 | settings/feedback.go:43 |
| 描述遇到的问题，附上脱敏后的诊断信息；发送前可以查看全部内容 | 删 | settings/feedback.go:52、80 |
| 反馈会以 POST {上报地址}/v1/reports 发送到你自己部署的服务；留空时反馈只能保存到文件。 | 填你自己部署的服务地址；留空则反馈只能保存到文件。 | settings/feedback.go:91 |
| 反馈会以 POST {上报地址}/v1/reports 发送到你自己部署的服务（例如 Cloudflare Worker）；接口约定见  | 反馈会发送到你自己部署的服务，接口约定见  | settings/feedback.go:193 |
| 。留空时反馈只能保存到文件，再自行发送。 | 。留空则反馈只能保存到文件。 | settings/feedback.go:195 |
| 可选；以 Authorization: Bearer 发送，保存在本机的安全存储中 | 可选，保存在本机的安全存储中 | settings/feedback.go:149 |
| 可选；以 Authorization: Bearer 发送，保存在系统钥匙串中 | 可选，保存在系统钥匙串中 | settings/feedback.go:225 |
| 可选；以 Authorization: Bearer 发送，保存在系统凭据管理器中 | 可选，保存在系统凭据管理器中 | settings/feedback.go:230 |
| 只发送错误摘要（时间、类别、脱敏后的消息与版本），不含诊断信息和日志；默认关闭 | 只发送错误摘要（时间、类别、脱敏后的消息与版本），不含诊断信息和日志 | settings/feedback.go:116、262 |

## T24 托盘面板与小对话框

| 原文 | 改成 | 位置 |
|---|---|---|
| 内核已启动 | 删 | overview/page.go:365、tray_panel_controls.go:47、tray_panel_nodes.go:42、palette.go:122（成功提示） |
| 内核已停止 | 删 | overview/page.go:367、tray_panel_controls.go:45、palette.go:113（成功提示） |
| 系统代理已开启 | 删 | overview/page.go:407、tray_panel_controls.go:72（成功提示），shell_sidebar.go:191（侧栏状态行） |
| 系统代理已关闭 | 删 | overview/page.go:405、tray_panel_controls.go:70、shell_dialogs.go:290（成功提示） |
| TUN 模式已开启 | 删 | tray_panel_controls.go:94（成功提示） |
| TUN 模式已关闭 | 删 | tray_panel_controls.go:92（成功提示） |
| 已切换到%s模式 | 删 | overview/page.go:522、tray_panel_controls.go:137（成功提示） |
| 导入订阅或添加节点后，即可在此快速切换 | 删 | tray_panel_nodes.go:27 |
| 启动内核后可浏览与切换节点 | 删 | tray_panel_nodes.go:38 |
| 开关系统代理 | 只在设置了全局快捷键时显示，内容只写快捷键 | tray_panel_controls.go:61（「系统代理」开关块的 Tooltip） |
| 这个版本没有附更新说明，可在发布页查看。 | 没有更新说明 | shell_update_dialog.go:115 |
| 说说遇到了什么问题。发送前会完整展示将要上传的内容，确认后才会发出。 | 发送前会展示将要上传的全部内容。 | feedback.go:200 |
| 还没有错误记录 | 删 | feedback.go:210 |
| 还没有设置上报地址：报告只能保存到文件，再自行发送。可在 设置 › 关于 › 反馈上报 中配置。 | 未设置上报地址，报告只能保存到文件。可在 设置 › 常规 › 关于 › 反馈上报 中配置。 | feedback.go:218 |
| 报告内容 | 删 | feedback.go:259 |
| 反馈已发送，谢谢！ | 反馈已发送 | feedback.go:324 |
| Lanflow 上次运行时意外退出。反馈时会附上崩溃记录，发送前可以查看全部内容。 | 反馈会附上崩溃记录，发送前可以查看全部内容。 | feedback.go:153 |

## T26 服务层与聚合模板的说明

行号以 main `f3bf547` 为准。示例数据 `internal/app/fake/fake.go` 里的同一句一起改。

| 原文 | 改成 | 位置 |
|---|---|---|
| 直连模式下所有流量都不经过代理，无需检查。切换到规则或全局模式后再检查。 | 所有流量都不经过代理。切换到规则或全局模式后再检查。 | internal/app/leak.go:136 |
| Lanflow 自己的连接不经过它建立的 VPN，在这里测到的只是 Lanflow 的直连路径，不能说明其他应用的流量是否经过 VPN，所以没有检测。 | 删 | internal/app/leak.go:298 |
| 应用的域名查询先到内核的 DNS 服务，再由内核按设置向上游查询。 | 删 | internal/app/leak.go:421 |
| 系统解析器返回的是 Lanflow 分配的 Fake-IP，说明应用的域名查询已由内核处理，不会直接发给运营商的 DNS。 | 系统解析器返回的是 Lanflow 分配的 Fake-IP。 | internal/app/leak.go:429；示例数据 internal/app/fake/fake.go:1544 同步改 |
| TUN 已开启，但系统解析器返回了真实地址（%s），说明域名查询绕过了内核，直接发给了系统 DNS（%s）。请在设置 › 代理中开启「自动设置系统 DNS」，或把系统 DNS 改为任意公网地址，让 TUN 接管 53 端口的查询。 | TUN 已开启，但系统解析器返回了真实地址（%s），域名查询直接发给了系统 DNS（%s）。请在设置 › TUN 中开启「自动设置系统 DNS」，或把系统 DNS 改为任意公网地址，让 TUN 接管 53 端口的查询。 | internal/app/leak.go:444 |
| TUN 已开启，但系统解析器返回了真实地址（%s），说明域名查询绕过了内核，直接发给了系统 DNS（%s）。请在系统网络设置中把当前连接的 DNS 改为公共 DNS，或检查本机 VPN/防病毒拦截，让 TUN 接管 53 端口的查询。 | TUN 已开启，但系统解析器返回了真实地址（%s），域名查询直接发给了系统 DNS（%s）。请在系统网络设置中把当前连接的 DNS 改为公共 DNS，或检查本机 VPN/防病毒拦截，让 TUN 接管 53 端口的查询。 | internal/app/leak.go:446 |
| 系统代理模式下，浏览器等遵守系统代理的应用把域名交给 Lanflow 处理，不会泄漏；不遵守系统代理的程序直接使用系统 DNS（%s）。要让所有应用的 DNS 请求经过 Lanflow，请开启 TUN 模式。 | 不遵守系统代理的程序直接使用系统 DNS（%s）。要让所有应用的 DNS 请求经过 Lanflow，请开启 TUN 模式。 | internal/app/leak.go:464；示例数据 internal/app/fake/fake.go:1552 同步改 |
| 系统 DNS 返回的地址既不是内核解析到的，也不是公共 DNS 解析到的，可能被运营商劫持或污染。CDN 域名在不同地区本来就会返回不同地址，若该域名使用 CDN，这可能是正常现象；若是普通域名，建议开启 TUN 或「自动设置系统 DNS」让查询经过 Lanflow。 | 可能被运营商劫持或污染。CDN 域名在不同地区会返回不同地址，可能是正常现象；若是普通域名，建议开启 TUN 或「自动设置系统 DNS」让查询经过 Lanflow。 | internal/app/leak.go:611 |
| 系统 DNS 返回的地址既不是内核解析到的，也不是公共 DNS 解析到的，可能被运营商劫持或污染。CDN 域名在不同地区本来就会返回不同地址，若该域名使用 CDN，这可能是正常现象；若是普通域名，建议开启 TUN 让查询经过 Lanflow。 | 可能被运营商劫持或污染。CDN 域名在不同地区会返回不同地址，可能是正常现象；若是普通域名，建议开启 TUN 让查询经过 Lanflow。 | internal/app/leak.go:613 |
| 系统解析器与至少一路独立查询返回了相同的地址，没有发现劫持或污染的迹象。内核与公共 DNS 的结果不同属正常现象（内核可能经代理在境外解析）。 | 仅当内核与公共 DNS 的结果不同时显示：内核与公共 DNS 的结果不同属正常现象：内核可能经代理在境外解析。 | internal/app/leak.go:629；示例数据 internal/app/fake/fake.go:1588 同步改 |
| 系统解析器的结果就是内核给出的，运营商的 DNS 没有参与。 | 删 | internal/app/leak.go:632 |
| 直接发出的 UDP 探测没有收到任何公共 STUN 服务器的回应：UDP 被网络拦截或 STUN 服务不可达。本次没有测到，无法确认浏览器的 WebRTC 是否会暴露真实 IP。 | UDP 被网络拦截或 STUN 服务不可达，无法确认浏览器的 WebRTC 是否会暴露真实 IP。 | internal/app/leak.go:682 |
| 系统代理模式只覆盖 TCP 的 HTTP/HTTPS 请求，而浏览器的 WebRTC 直接用 UDP 向 STUN 服务器询问公网地址，网站可借此拿到真实 IP。要堵住这个口子，请开启 TUN 模式让 UDP 也经过 Lanflow。 | 系统代理只覆盖 HTTP/HTTPS 请求，浏览器的 WebRTC 用 UDP 直接询问公网地址，网站可借此拿到真实 IP。请开启 TUN 模式，让 UDP 也经过 Lanflow。 | internal/app/leak.go:743；示例数据 internal/app/fake/fake.go:1554 有相近的一句，一并改 |
| 本次没有取得代理出口。STUN 服务器看到的地址与上次测得的出口相同，也不是本机公网地址，说明直接发出的 UDP 已被接管。 | 本次没有取得代理出口，但 STUN 看到的不是本机公网地址。 | internal/app/leak.go:774 |
| STUN 服务器看到的是代理出口地址，说明直接发出的 UDP 已被接管；浏览器的 WebRTC 不会暴露真实 IP。 | 浏览器的 WebRTC 不会暴露真实 IP。 | internal/app/leak.go:778；示例数据 internal/app/fake/fake.go:1546 同步改 |
| Lanflow 默认让 TUN 同时接管 IPv6；请检查订阅或覆写中是否设置了 ipv6: false、改动了 tun.inet6-address 或 tun.route-address，改好后重启内核再检查。临时的办法是在系统网络设置中关闭 IPv6。 | 请检查订阅或覆写中是否设置了 ipv6: false、改动了 tun.inet6-address 或 tun.route-address，改好后重启内核再检查。也可以先在系统网络设置中关闭 IPv6。 | internal/app/leak.go:905 |
| 本机经 %s 有 IPv6 默认路由，而 TUN 没有接管 IPv6（::/0 不经过 TUN）。支持 IPv6 的网站会被应用直接连接，不经过代理。%s。 | 本机经 %s 有 IPv6 默认路由，而 TUN 没有接管 IPv6。支持 IPv6 的网站会被应用直接连接。%s。 | internal/app/leak.go:925 |
| 系统的 IPv6 路由指向 Lanflow，强制走 IPv6 的请求进入了内核，并从 %s 出去，这不是本机的地址。 | 系统的 IPv6 路由指向 Lanflow，出口不是本机地址。 | internal/app/leak.go:936 |
| 系统的 IPv6 路由指向 Lanflow，应用的 IPv6 连接都会进入内核，不会绕过代理；本次经 IPv6 访问外网失败（%v），可能是 Lanflow 的 IPv6 设置已关闭，或节点不支持 IPv6。 | 应用的 IPv6 连接不会绕过代理。本次经 IPv6 访问外网失败（%v），可能是 Lanflow 的 IPv6 设置已关闭，或节点不支持 IPv6。 | internal/app/leak.go:943 |
| 系统代理模式下，浏览器等遵守系统代理的应用经代理访问，不受影响；不遵守系统代理的程序对支持 IPv6 的网站会直接连接。开启 TUN 模式可接管全部流量。 | 不遵守系统代理的程序会直接连接支持 IPv6 的网站。开启 TUN 模式可接管全部流量。 | internal/app/leak.go:954 |
| 没有 IPv6 连接，也就不存在 IPv6 流量绕过代理的问题。 | 删 | internal/app/leak.go:964；示例数据 internal/app/fake/fake.go:1545、1553 同步改 |
| Netflix 未在这个地区开通 | 所在地区尚未开通 | internal/app/unlock_judges.go:264（unlock_test.go:323 的期望值同步改） |
| TikTok 不在香港提供服务 | 不在香港提供服务 | internal/app/unlock_judges.go:391（unlock_test.go:350–352 的期望值同步改） |
| 能返回搜索结果 | 删 | internal/app/unlock_judges.go:445（unlock_test.go:368 的期望值改为空） |
| 手动选择代理节点 | 删 | internal/profile/aggregate_catalog.go:83 |
| 自动选择最快节点 | 删 | internal/profile/aggregate_catalog.go:84 |
| 拦截广告和追踪器 | 广告和追踪器 | internal/profile/aggregate_catalog.go:85 |
| Google Gemini (Bard) 等 | 删 | internal/profile/aggregate_catalog.go:89 |
| YouTube 视频、YouTube Music | 含 YouTube Music | internal/profile/aggregate_catalog.go:90 |
| Twitter/X 社交平台 | 删 | internal/profile/aggregate_catalog.go:97 |
| Discord 语音聊天 | 删 | internal/profile/aggregate_catalog.go:99 |
| Disney+ 视频 | 删 | internal/profile/aggregate_catalog.go:104 |
| Steam 游戏平台 | 删 | internal/profile/aggregate_catalog.go:109 |
| Google Scholar 学术搜索 | 删 | internal/profile/aggregate_catalog.go:124 |
| 局域网和私有IP直连 | 局域网和私有 IP | internal/profile/aggregate_catalog.go:131 |
| 国内网站和服务直连 | 删 | internal/profile/aggregate_catalog.go:132 |
| 成人网站（默认关闭） | 删 | internal/profile/aggregate_catalog.go:128 |
| 基础代理组 + 国内外分流 | 广告拦截、国内外分流 | internal/profile/aggregate_catalog.go:198 |
| 完整代理组 + 常用规则 | 另加 AI、YouTube、Telegram 等常用服务 | internal/profile/aggregate_catalog.go:199 |
| 全部功能 + 扩展规则集 | 另加流媒体、社交、游戏、金融等 | internal/profile/aggregate_catalog.go:201 |
| STUN 看到的是 %s，而本次测得的代理出口是 %s，一个是 IPv4，一个是 IPv6，不能直接比较。它也不是已知的本机地址。 | STUN 看到的 %s 没有同类型的代理出口可比，也不是已知的本机地址。 | internal/app/leak.go:716 |
| Telegram 消息和通话 | Telegram，含通话 | internal/profile/aggregate_catalog.go:96 |
| Netflix 视频 | Netflix | internal/profile/aggregate_catalog.go:103 |
| 若是普通域名，建议开启 TUN 让查询经过 Lanflow。 | 仅当 TUN 未开启（p.dns.path.tun 为 false）时显示这一句。TUN 已开启时：613 去掉这一句；611 改为「若是普通域名，建议开启「自动设置系统 DNS」让查询经过 Lanflow。」 | internal/app/leak.go:613（611 同理） |
| 系统解析器返回的是真实地址（%s），与内核一致，但不能证明查询经过 Lanflow：许多域名在各处都解析到同一组地址。TUN 默认劫持所有发往 53 端口的查询；如果系统 DNS（%s）使用 DoH/DoT，查询会绕过内核。 | 系统解析器返回的是真实地址（%s），与内核一致，但不能证明查询经过 Lanflow：许多域名在各处都解析到同一组地址。如果系统 DNS（%s）使用 DoH/DoT，查询会绕过内核。 | internal/app/leak.go:457 |
| 经内核和直接查询系统 DNS 返回的都是真实地址，而两者结果不同（系统：%s；内核：%s）。TUN 默认劫持所有发往 53 端口的查询；如果系统 DNS（%s）使用 DoH/DoT，查询会绕过内核。 | 系统和内核返回的都是真实地址，但结果不同（系统：%s；内核：%s）。如果系统 DNS（%s）使用 DoH/DoT，查询会绕过内核。 | internal/app/leak.go:459 |
| 至少一路解析没有返回结果（超时或被拦截）。直接发往公共 DNS 的 UDP 查询若总是超时，通常是网络拦截了 53 端口的外部查询。 | 至少一路解析没有返回结果。公共 DNS 若总是超时，通常是网络拦截了 53 端口的外部查询。 | internal/app/leak.go:622 |
| 没有能确认系统的默认路由属于 Lanflow 的 TUN。STUN 服务器看到的是代理出口地址，本次没有暴露真实 IP。 | 没能确认系统的默认路由属于 Lanflow 的 TUN。本次没有暴露真实 IP。 | internal/app/leak.go:770 |
| 强制走 IPv6 的请求直接从本机地址 %s 出去，而不是代理节点。TUN 没有接管 IPv6，支持 IPv6 的网站会被应用直接连接。 | IPv6 请求直接从本机地址 %s 出去。TUN 没有接管 IPv6，支持 IPv6 的网站会被应用直接连接。 | internal/app/leak.go:918 |
| 系统的 IPv6 路由指向 Lanflow，测试请求却从本机地址 %s 出去：规则让 %s 直连。要让它走代理，请修改对应的规则。 | 测试请求从本机地址 %s 出去：规则让 %s 直连。要让它走代理，请修改对应的规则。 | internal/app/leak.go:929 |
| 系统的 IPv6 路由指向 Lanflow。本机网卡上没有公网 IPv6 地址，可能经过 NAT，无从对比；测试域名也可能按规则直连。 | 本机网卡上没有公网 IPv6 地址，可能经过 NAT，无从对比；测试域名也可能按规则直连。 | internal/app/leak.go:932 |
| 系统的 IPv6 路由指向 Lanflow，应用的 IPv6 连接都会进入内核；但%s，无法确认它从哪里出去。 | %s，无法确认 IPv6 流量从哪里出去。 | internal/app/leak.go:939 |
| 非中国域名走代理 | 国外域名 | internal/profile/aggregate_catalog.go:133 |
