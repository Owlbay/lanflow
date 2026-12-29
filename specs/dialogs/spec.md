# 弹窗重做
状态：已完成，遗留和没验证的见文末「完成情况」

> 设计稿和截图已从仓库删除，在 Git 历史里：`git show c2610ddc:specs/dialogs/refs/dialog.html`，截图在同一目录。
> 截图与本文不一致时以本文为准。行号按提交 `26ea5a0`，之后有移动，按函数名找。没写目录的路径省略 `internal/view/`。

## 目标
确认框、底部面板、菜单、选择列表、表单三端用同一套样子和操作，手机优先。

**按钮永远在底部，标题永远在左上，内容和设置页一样是分组的行。** 三端只差停靠位置和尺寸。

例子：在手机上从链接导入订阅。面板从底部升起，点「粘贴」填好链接，键盘弹出时「取消」「导入」贴着键盘，拇指就能点到。链接写错了，那一行描红边并写明原因，改掉就消失。导入失败，填的内容都还在，原因写在按钮上方。

## 非目标
- 提示条、横幅、消息：见 [notifications](../notifications/spec.md)。
- 授权的时机和文案：见 [permission-on-use](../permission-on-use/spec.md)。
- 菜单栏面板的布局：见 [tray-panel](../tray-panel/spec.md)，只共用颜色。
- 减少表单字段；改免责声明的文字。
- 手机上已经是整页的内容不改回弹窗。

## 约束
- MyGo v0.11.1，不升级、不改源码。
- 颜色、圆角、间距只用 [notifications](../notifications/spec.md) §5 和本文 §3 的令牌，不写死。
- 新文案走 `i18n`，简体中文、英语、日语、韩语都要有。
- 点弹窗里的按钮不收键盘，沿用 `env.DialogButton` 的做法（`DESIGN.md` §5.4）。
- 开发机上不启动 Mac 版；用离屏测试和快照，手感在 iOS 模拟器和真机上看。

## 设计

### 1. 现状问题
| # | 问题 | 位置 |
|---|---|---|
| 1 | 手机上按钮有两套位置：表单在标题栏两端，其余在底部右侧。确认按钮离拇指最远 | `env/sheet.go:285`、`env/dialog.go:169` |
| 2 | 键盘弹出时确认按钮在屏幕中上部，面板底部却留一大片空白 | 同上 |
| 3 | 同是「关掉」，写成关闭、完成、好、稍后、不用了 | `shell_dialogs.go:185`、`subs/dialogs.go:187`、`proxies/chains.go:258`、`feedback.go:164` |
| 4 | 标题在手机居中，在确认框和桌面靠左；手机上还有没用的「放大」 | `env/sheet.go:285`、`env/dialog.go:281` |
| 5 | 字段名有的是粗体正文，有的是灰色小字 | `subs/dialogs.go:319`、`rules/ruleform/form.go:152`、`netpage/sites.go:183` |
| 6 | 下拉是宽窄不一的灰胶囊；链路每一跳后面挤三个图标按钮 | `env/menu.go:78`、`proxies/chains.go:410` |
| 7 | 选节点、选代理组用没有搜索的弹出菜单，几十项要一直滚 | `proxies/chains.go:410`、`rules/ruleform/form.go:137`、`capture/editor.go:153` |
| 8 | 「添加节点」菜单 12 项，协议进表单后还能再选一次 | `proxies/page.go:462`、`proxies/manual_dialog.go:444` |
| 9 | 订阅菜单里的「打开官网」在没有网址时一直置灰 | `subs/page.go:619` |
| 10 | 说明多且重复：反馈框 4 段，链路框 2 段 | `feedback.go:243`、`proxies/chains.go:442` |
| 11 | 「放弃修改？」的按钮是「取消 / 放弃」，「取消」指哪一个不清楚 | `env/dialog.go:267` |
| 12 | 深色下对话框、菜单和卡片同色，叠在一起只剩一条细边 | `env/sheet.go:121`、`env/menu.go:92` |
| 13 | 表单会随窗口变宽到 1.75 倍，大窗口里一行输入框有 800 宽 | `env/dialog.go:101` |
| 14 | 同步文件夹中已有配置：底部 4 个按钮 | `settings/configsync.go:674` |
| 15 | 免责声明：标题、卡片、勾选、按钮四块散开，勾选框 15，行距约 1.2 | `shell_disclaimer.go:43` |

### 2. 用哪一种
先问能不能不弹，再选。

| 形式 | 什么时候用 | 手机 | 平板、桌面 |
|---|---|---|---|
| 不弹 | 改一个值；报告结果；要长时间停留 | 就地改；通知；页面 | 同左 |
| 确认框 | 撤不回来，或会断开正在用的连接 | 居中 326 | 居中 400 |
| 表单 | 填几项再提交 | 底部面板 | 居中 460 |
| 查看 | 只读：配置、报错、差异 | 底部面板，右上 × | 居中 680，右上 ×，可放大 |
| 菜单 | 不超过 8 项，长度固定 | 从按钮展开 | 从按钮展开 |
| 选择列表 | 超过 8 项，或长度不定 | 面板里推进下一层，带搜索 | 从那一行展开，带搜索 |
| 整页 | 免责声明、欢迎 | 整页 | 居中卡片 640 |

能撤销的操作不确认，直接做，由通知给「撤销」（沿用 `docs/design.md` §6.4）。弹窗之上最多再有一个确认框（如「放弃修改？」「恢复备份？」、授权说明）或系统授权框；确认框关掉后才出系统授权框，不再叠别的。

### 3. 共用样式
沿用 [notifications](../notifications/spec.md) §5。这里只写弹窗用到的，以及它没规定、本文补上的（标「补」）。

#### 3.1 颜色

| 用处 | 浅 | 深 | 令牌 |
|---|---|---|---|
| 浮层底 | #FFFFFF | #2A2A2E | 新值 |
| 分组块、代码 | #F2F2F4 | #1D1D20 | 浅 `Bg`，深 `Card` |
| 按钮底 | #EDEDF0 | #3E3E44 | 浅 `Track`，深新值 |
| 浮层分隔线 | #EEEEF1 | #3A3A40 | 浅 `Hair`，深新值 |
| 补：分组块里的分隔线 | #E3E3E7 | #323237 | `Line` |
| 补：分组块里的按钮、国家标 | #FFFFFF | #3E3E44 | 浅 `Card`，深同上 |
| 补：桌面输入框底 | #FFFFFF | #2A2A2E | 同浮层底 |

「补」的原因：`Hair` 和 `Track` 放在 #F2F2F4 上几乎看不见。

**如果不同意深色提亮**，菜单、对话框、面板一起退回现有令牌，布局不变：

| 用处 | 退回 |
|---|---|
| 浮层底、桌面输入框底 | `Card` #1D1D20 |
| 分组块 | `Bg` #111113 |
| 按钮底 | `Track` #2A2A2E |
| 浮层分隔线 | `Hair` #28282C |

主题色仍只有一个 `Accent`，换主题不用改弹窗。

#### 3.2 尺寸

| 项 | 桌面 | 平板 | 手机 |
|---|---|---|---|
| 圆角：对话框 / 面板 / 菜单 / 分组块 | 22 / — / 14 / 14 | 22 / — / 18 / 14 | 30 / 顶部 34 / 18 / 14 |
| 宽：确认 / 表单 / 代码和长列表 | 400 / 460 / 680 | 同左 | 326 / 屏宽 / 屏宽；横屏都是最宽 460 |
| 内边距 | 22 | 上 24，左右下 20 | 同平板；底部留 16 和安全区中较大的 |
| 标题 | 17，600，靠左，最多两行 | 同左 | 同左 |
| 内容到按钮 | 18 | 18 | 18 |
| 按钮高 | 32 | 44 | 44 |
| 选择行、开关行 | 44 | 52 | 52 |
| 输入行 | 44，标签在左 | 64，标签在上 | 64，标签在上 |
| 菜单项高 / 最小宽 / 最大宽 | 34 / 176 / 280 | 44 / 200 / 280 | 44 / 200 / 280 |
| ×：看上去 / 点击 | 28 / 32 | 32 / 44 | 32 / 44 |

桌面标签列跟最长的标签走，92 到 168；再长就折两行。表单宽度固定，不再随窗口变宽；只有代码和长列表可以放大。

代码、差异、数据包列表用 680 一档。授权和组件的确认框也用这里的内边距，不再单独一套。

#### 3.3 标题行和关闭

- 有「取消」的不放 ×；只读的、改了立刻生效的放 ×，不放「关闭 / 好 / 完成」。
- 「复制」是 × 左边的图标，点了变成勾，1.5 秒后还原。
- 「放大」只在桌面、平板的 680 类里有。
- 有下一层时，标题左边出现返回箭头。
- 内容滚动后，标题下面和按钮上面各出现一条细线；没滚动时没有。

#### 3.4 按钮

| 情况 | 手机竖屏 | 平板、桌面、手机横屏 |
|---|---|---|
| 一个 | 占满一行 | 靠右 |
| 两个 | 等宽，取消在左，动作在右 | 靠右，取消在左，动作在右 |
| 放不下，或字号 ≥ 1.5 倍 | 上下排，动作在上，取消在下，至少高 56 | 同左 |
| 三个 | 不出现：第三个动作放进内容，做成一行 | 只有 agent 授权保留三个，它只在桌面有 |
| 危险 | 红底 `BadFill`，默认焦点在取消 | 同左 |

蓝底只给确认。按钮写动作本身（「移除」「导入」），不写「确定」。删除类动作放在编辑表单内容的最后一组，红字，不放按钮行。

**日语、韩语**：手机确认框里可放 286 宽，日语「キャンセル」占约 109。动作词超过约 8 个全角字就放不下，按上面的规则自动上下排，不缩字、不省略。设计稿里有「ダウンロードしてインストール」的例子。

#### 3.5 行

- **输入行**：标签 12 灰字，内容 17。整行可点。出错时整行描红边，原因写在同一行里，代替占位文字。
- **选择行**：标签在左，当前值加上下箭头在右，整行可点；菜单从右侧的值展开。
- **开关行**：只有不解释就会误会时才带一行说明。
- 相关的行放在一块里，块之间 12。不给每块起标题，除非有三块以上且看不出关系。

### 4. 手机
| 情形 | 规定 |
|---|---|
| 高度 | 随内容；最高到状态栏下 8。只有一个停靠高度，不做半屏、全屏两档 |
| 拖动收起 | 从把手和标题区拖；内容滚到顶后继续下拉也行。超过 90，或超过 24 且快于 500/秒就收起；否则 280 毫秒弹回。过线时轻触一次 |
| 有改动时拖走 | 面板回原位，弹「放弃修改？」，按钮「继续编辑 / 放弃」，默认焦点在继续编辑 |
| 键盘 | 整个面板停在键盘上方，按钮贴着键盘；正在输入的行滚到看得见。打开表单不自动弹键盘，只有一个输入框的才弹 |
| 横屏 | 面板居中，最宽 460，按钮靠右。再弹出键盘，高度不够时按钮并到标题行右侧 |
| 单手 | 两个按钮都在底部；关闭还可以下拉，不必够右上角 |
| 安卓返回 | 依次关：键盘 → 菜单 → 下一层 → 面板（有改动先问）。和 Esc 一致 |
| 大字号 ≥ 1.5 倍 | 按钮上下排；选择行的值换到下一行；确认框宽改为屏宽 − 32 |
| 360 宽 | 尺寸不变，靠折行和上下排；设计稿里每个场景都查过 |

平板用桌面的位置、手机的尺寸。

### 5. 动效
| 动作 | 样子 | 进 / 出 |
|---|---|---|
| 面板 | 从底部升起，遮罩同时变暗 | 320 / 220 毫秒 |
| 对话框 | 96% 放大并淡入 | 240 / 180 毫秒 |
| 菜单、选择列表 | 从触发处的角 94% 放大 | 180 / 180 毫秒 |
| 进入下一层 | 从右侧 40 处滑入，面板高度一起变 | 240 毫秒 |

都能中途打断，从当前位置去新目标。「减弱动态效果」：同样时长，只淡入淡出；拖动仍然跟手，弹回时直接归位。

### 6. 状态、键盘和读屏
| 状态 | 样子 |
|---|---|
| 还不能提交 | 确认按钮置灰。只用于必填项为空 |
| 校验出错 | 点确认后标出错的行，滚过去并聚焦；改动后错误立刻消失 |
| 处理中 | 确认按钮变成转圈加「正在导入…」；其余都不可点，也不能下拉或返回 |
| 提交失败 | 内容不动，按钮上方一行红字说原因和下一步；按钮恢复，可直接重试 |
| 点「取消」 | 直接关，不问（沿用决策 21） |
| 点遮罩、下拉、Esc、返回 | 没改动就关；有改动先问 |
| 系统代理未恢复 | 点外面和 Esc 都不关，必须选一个（现有行为） |

- **焦点**：打开后，确认框在「取消」；桌面表单在第一个输入框；查看类在 ×。关掉后回到打开它的按钮。Tab 不出弹窗。
- **快捷键**：Enter 提交（多行输入用 ⌘/Ctrl+Enter），危险确认不响应未聚焦的 Enter。菜单用上下键、首字母、Enter、Esc。
- **读屏**：确认框是 alertdialog，其余是 dialog，名字取标题；出错和完成会读出来；菜单项读出是否选中。
- **高对比度**：浮层加 1px `Outline` 描边，灰字换成 `Text`。

### 7. 免责声明
`shell_disclaimer.go`，文字在 `disclaimer/disclaimer.go`，一个字没改。

| | 手机 | 平板、桌面 |
|---|---|---|
| 容器 | 铺满整页，不套卡片 | 居中一张卡片，宽 640（现值） |
| 标题 | 应用图标 44 加标题，跟正文一起滚 | 桌面图标 36，在卡片里 |
| 正文 | 行距 1.6，节标题 600 | 13，行距 1.55；桌面默认窗口一屏放完 |
| 底部 | 固定：勾选一行，按钮占满一行 | 固定在卡片底：勾选在左，按钮在右 |

- 勾选整行可点，手机上方框看上去 24。
- 「向下滚动查看其余内容」浮在正文下沿，点一下翻一屏，到底消失。只是提示，不强制滚到底，和现在一样。
- 桌面有「不同意并退出」，手机和平板没有，和现在一样。
- 保存失败的红字在按钮上方。
- 横屏：勾选和按钮同一行。

### 8. 逐个清单
没写文案的就是文案不变。全部套用第 3 节样式，下面只写额外的改动。

#### 8.1 确认框

共用入口 `shell_dialogs.go:87`；样式改一处，全部生效。

| 位置 | 标题 | 改动 |
|---|---|---|
| `shell_dialogs.go` AskQuit | 退出 | 只改样式 |
| `shell_dialogs.go:246` | 系统代理未恢复 | 去掉标题前的图标；「保持开启并启动内核」长，自动上下排 |
| `env/dialog.go:267` | 放弃修改？ | 按钮改「继续编辑 / 放弃」；只叠一层遮罩 |
| `subs/aggregate.go:233` | 放弃修改？ | 同上，用同一个 |
| `settings/page.go:436` | 放弃未应用的更改？ | 按钮改「继续编辑 / 放弃」 |
| `settings/kernel.go:32` | 更新内核 | 标题改「更新内核？」；授权部分以 [permission-on-use](../permission-on-use/spec.md) 为准 |
| `settings/cores.go:236` | 切换内核 | 标题改「切换内核？」；同上 |
| `settings/cores.go:200` | 删除内核？ | 只改样式 |
| `settings/backup.go:263`、`settings/backup.go:443` | 恢复备份？ | 正文改「会替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。」 |
| `settings/backup.go:272`、`settings/backup.go:452` | 删除备份？ | 正文「此操作无法撤销。」保留 |
| `settings/databundle.go:431`、`settings/databundle_phone.go:566` | 不加密导出？/ 明文导出？ | 两处统一为「不加密导出？」和桌面正文 |
| `settings/databundle_phone.go:473` | 应用这些更改？ | 只改样式 |
| `settings/general.go:66` | 以管理员身份重新启动？ | 随「以管理员启动」一起去掉（[permission-on-use](../permission-on-use/spec.md) 决策 5） |
| `settings/tailscale_builtin.go:226` | 退出登录？ | 只改样式 |
| `settings/configsync.go:430`、`settings/configsync.go:460`、`settings/configsync.go:465` | 覆盖 / 保留 / 改用副本？ | 只改样式 |
| `settings/syncpass.go:144`、`settings/syncpass.go:159` | 关闭加密 / 忘记口令？ | 只改样式 |
| `capture/page.go:421` | 导出含正文的 HAR？ | 只改样式，警告不删 |
| `capture/page.go:430` | 重新生成根证书？ | 只改样式；正文按 permission-on-use §2.1 补一句 |
| `capture/page.go:434` | 移除根证书？ | 正文改「关闭解密，从系统信任中移除根证书，并删除私钥。再次开启需要重新安装。」到期后从横幅点「移除…」用 permission-on-use §2.1 的正文 |
| `capture/page.go:504` | 清理旧版根证书？ | 只改样式 |
| `capture/editor.go:259` | 不自动关闭解密？ | 只改样式 |
| `capture/editor.go:305`、`capture/editor.go:314` | 解密 …？ | 主机名过长时从中间省略 |
| `conns/page.go:568`、`conns/page.go:586` | 断开连接？ | 只改样式 |
| `stats/page.go:273` | 重置统计？ | 正文改「会删除全部流量记录，无法恢复。」 |
| `probe/settings.go:61` | 清除检测历史？ | 只改样式 |
| `probe/report.go:147` | 导出完整报告？ | 只改样式 |
| `env/tun.go:105`、`env/tun.go:124` | 安装、重装权限组件 | 文案和流程以 [permission-on-use](../permission-on-use/spec.md) 为准，这里只给样式 |

首次关窗的提问见 [notifications](../notifications/spec.md) §2.3，用本节样式。

#### 8.2 表单

| 位置 | 标题 | 改动 |
|---|---|---|
| `subs/dialogs.go:282` | 从链接导入 | 链接行右侧加「粘贴」；「高级：User-Agent、通过代理下载」改「高级」 |
| `subs/dialogs.go:429` | 编辑订阅 | 三组：名称和链接；更新；User-Agent 和超时 |
| `proxies/manual_dialog.go:437` | 添加 / 编辑节点 | 协议是第一行；字段名去掉「（Cipher）」「（Network）」；「节点端口」改「端口」；删除放最后一组 |
| `proxies/chains.go:233` | 链式代理 | 每条是一行，点进去编辑；开关留在行上；「新建链路」是最后一行；去掉「完成」 |
| `proxies/chains.go:376` | 新建 / 编辑链路 | 是上面那框的下一层，用返回箭头；每跳一行，上移、下移、移除收进 ⋯；去掉「返回」 |
| `rules/ruleform/form.go:107` | 添加 / 编辑规则 | 「走向」改选择列表；删除放最后一组 |
| `rules/testdialog.go:30` | 测试地址 | 查看类，右上 ×；「定位到该规则」「添加自定义规则」是结果下的两行 |
| `netpage/sites.go:173` | 添加网站 | 只改样式 |
| `subs/aggregate_dialogs.go:167` | 来源编辑 | 改动立刻进草稿，所以右上 ×，去掉「完成」；「启用这个来源」成为第一行 |
| `subs/aggregate_dialogs.go:211` | 自动处理 | 只改样式 |
| `subs/aggregate_dialogs.go:255` | 批量编辑 | 说明只留一句；按钮「完成」改「应用」 |
| `subs/aggregate_dialogs.go:315` | 添加 / 编辑分组 | 成员用选择列表多选 |
| `subs/aggregate_dialogs.go:427` | 规则库 | 一个分组块里的行，去掉每行灰盒；目标组是第一行；右上 × |
| `subs/aggregate_dialogs.go:542` | 批量导入规则 | 只改样式 |
| `subs/aggregate_dialogs.go:584` | 保存为模板 | 只改样式 |
| `subs/aggregate_dialogs.go:599` | 我的模板 | 查看类，右上 × |
| `settings/kernel.go:55` | 导出设置 | 按钮「选择位置并导出…」改「导出…」 |
| `settings/backup.go:291` | WebDAV 网盘 | 「测试连接」成为内容最后一行，结果写在该行 |
| `settings/backup.go:402` | 服务器上的备份 | 查看类；恢复、删除收进每行 ⋯ |
| `settings/cores.go:320` | 安装其他版本 | 查看类，680，右上 × |
| `settings/override.go:397` | 重命名 / 新建覆写 | 只改样式，打开即弹键盘 |
| `settings/override.go:410` | 从链接导入覆写 | 与「从链接导入」同一个样子 |
| `settings/override.go:443` | 选择覆写 | 标题只写「选择覆写」，订阅名做副标题 |
| `settings/override_editor.go:128` | 编辑覆写 | 680，可放大；「预览差异」推进下一层 |
| `settings/tailscale_builtin.go:177` | 内置 Tailscale | 登录、清除密钥、退出登录都做成行 |
| `settings/tailscale.go:130`、`settings/atrust.go:185` | Tailscale / aTrust 兼容配置 | 按钮不再折行 |
| `settings/phone_android_ui.go:142` | 分应用代理（平板） | 「自动选取」「清空」收进标题右侧 ⋯ |
| `settings/databundle.go:494` | 导入变更 | 680；每项冲突一行选择 |
| `settings/databundle.go:563`、`settings/databundle.go:588` | 导出 .lanflow / 输入导出口令 | 只改样式 |
| `settings/feedback.go:169` | 反馈上报 | 只改样式 |
| `settings/configsync.go:674` | 同步文件夹中已有配置 | 见 §9 |
| `settings/proxy_tun.go:164` | 按行编辑 | 「恢复默认」是内容最后一行 |
| `settings/syncpass.go:305` | 同步口令 | 只改样式 |
| `capture/replay.go:246` | 重新发送请求 | 680，可放大；「复制为 cURL」「清空」收进 ⋯ |
| `probe/settings.go:71` | 检测设置 | 即改即存，右上 ×，去掉「完成」 |
| `feedback.go:206` | 反馈问题 | 见 §9 |

#### 8.3 查看和提示

| 位置 | 标题 | 改动 |
|---|---|---|
| `subs/dialogs.go:149` | 查看配置 | 标题只写订阅名，「原始内容，未应用覆写」做副标题；复制、× 在右上 |
| `settings/runtime_config.go:70` | 运行时配置 | 同上；手机上来源写在该段第一行的上方，不再挤在右侧竖着折行 |
| `settings/configsync.go:762` | 配置差异 | 同上 |
| `shell_dialogs.go:175` | 错误详情 | 标题直接写出了什么事，如「更新失败」；去掉「好」 |
| `shell_dialogs.go:195` | 配置无法使用 | 开着时不再同时出提示条；「复制错误」成为图标 |
| `shell_update_dialog.go:102` | 新版本 | 当前版本做副标题；「前往发布页」见 §9 |
| `agents.go:119` | agent 授权 | 只在桌面。保留「拒绝 / 仅本次 / 始终允许」；说明只留请求方、要做什么、范围；剩余时间放在按钮行左侧（notifications §8） |
| `feedback.go:157` | 上次意外退出 | 不再是弹窗，由通知设计改成卡片 |
| `palette.go:463` | 全局搜索 | 位置和宽 560 不变，只换颜色 |
| `importlink.go:68` | 松开以导入 | 不变 |

#### 8.4 菜单

共用入口 `env/menu.go:31`、`env/menu.go:45`、`env/menu.go:78`；下面只列要动内容的。

| 位置 | 改动 |
|---|---|
| `proxies/page.go:462` | 12 项 →「从剪贴板导入」「手动填写…」 |
| `subs/page.go:568` | 「打开官网」没有网址时不出现；顺序：使用、更新 ｜ 编辑、覆写、查看、复制 ｜ 删除 |
| `stats/page.go:397` | 首项是行上放不下的详情，现在画成置灰的菜单项，像坏掉的按钮 → 改成菜单顶部的一段灰字，读屏能读、不能选中 |
| `proxies/group.go:450`、`proxies/node.go:249` | 「添加节点」不做子菜单，打开表单 |
| `proxies/chains.go:410`、`rules/ruleform/form.go:137`、`subs/aggregate_left.go:714`、`subs/aggregate_dialogs.go:442`、`subs/aggregate_left.go:556`、`subs/aggregate_phone.go:535`、`probe/page.go:381`（检测页「出口」） | 改选择列表：节点和代理组数量不定 |
| `rules/ruleform/form.go:114`、`subs/aggregate_left.go:705`、`proxies/manual_dialog.go:444` | 改选择列表：超过 8 项 |
| `capture/editor.go:153` | 改选择列表，可多选，带搜索 |
| `subs/aggregate_left.go:354`、`settings/wifi.go:81` | 订阅超过 8 个时自动变选择列表 |

只换样式的：`overview/phone.go:37`；`proxies/phone.go:57`、`proxies/phone.go:198`、`proxies/page.go:363`、`proxies/page.go:517`、`proxies/page.go:533`、`proxies/node.go:342`、`proxies/node.go:488`、`proxies/group.go:531`、`proxies/chains.go:290`、`proxies/chains.go:316`、`proxies/manual_dialog.go:688`、`proxies/manual_dialog.go:721`、`proxies/manual_dialog.go:802`、`proxies/manual_dialog.go:807`、`proxies/manual_dialog.go:878`；`subs/page.go:400`、`subs/page.go:449`、`subs/phone.go:139`、`subs/phone.go:231`、`subs/dialogs.go:455`、`subs/aggregate_list.go:203`、`subs/aggregate_list.go:242`、`subs/aggregate_left.go:186`、`subs/aggregate_left.go:221`、`subs/aggregate_left.go:813`、`subs/aggregate_phone.go:67`、`subs/aggregate_phone.go:219`、`subs/aggregate_dialogs.go:322`；`conns/phone.go:73`、`conns/phone.go:146`、`conns/page.go:891`；`capture/phone.go:116`、`capture/phone.go:146`、`capture/phone.go:231`、`capture/list.go:404`、`capture/list.go:444`、`capture/detail.go:144`、`capture/replay.go:236`；`logs/phone.go:64`；`rules/phone.go:67`、`rules/phone.go:272`、`rules/page.go:550`、`rules/table.go:307`、`rules/table.go:372`；`netpage/phone.go:102`、`netpage/phone.go:115`、`netpage/sites.go:97`、`netpage/sites.go:137`、`netpage/dns.go:86`；`stats/page.go:226`、`stats/page.go:228`、`stats/phone.go:14`、`stats/phone.go:15`、`stats/list.go:285`；`probe/phone.go:22`；`settings/page.go:668`、`settings/override.go:238`、`settings/override.go:264`、`settings/configsync.go:188`。

菜单栏面板里的两个（`tray_panel.go:366`、`tray_panel_controls.go:314`）归菜单栏设计管，只共用颜色。

手机上已经是推入页的（WebDAV、备份列表、同步口令、数据包、上报令牌、hosts、检测设置、分应用代理、聚合编辑器、连接和抓包详情、已有配置、配置差异）仍是页面，只把里面的行和按钮换成同一套。

### 9. 改操作顺序的
字段都没减。这些动了操作顺序，所以单列：

| 改动 | 理由 |
|---|---|
| 添加节点：先进表单，再选协议 | 表单里本来就能选协议，选两次多余 |
| 长下拉改成带搜索的列表，手机上推进下一层 | 几十个节点在弹出菜单里找不到 |
| 链路的列表和编辑是同一个面板的两层 | 现在也是同一个框切换，只是用「返回」「完成」两个按钮来走 |
| 导入时点「粘贴」才读剪贴板 | 打开时不读，就不会没点就弹「允许粘贴」；点了「粘贴」后 iOS 仍可能问一次 |
| 同步文件夹中已有配置：「预览差异」一行，两个单选「使用文件中的配置」「用本机配置覆盖文件」，底部「取消 / 继续」；选前「继续」置灰 | 4 个按钮分不出主次，误点会覆盖文件 |
| 新版本：「前往发布页」变成内容最后一行「在浏览器中查看全部更新」 | 手机一行放不下三个 |
| 反馈预览步：「返回修改」变成标题左侧箭头，底部「保存到文件… / 发送」；没设上报地址时只有「保存到文件…」，原来的蓝色提示条去掉 | 同上；按钮已经说明只能保存 |

### 10. MyGo 的限制
| 事 | 结论 |
|---|---|
| 面板跟着安卓「预测性返回」手势走 | **做不到**。只有 `ui.Router` 收得到进度（`ui/touch_back.go`）。松手后面板照常收起，过程中不动 |
| 内容滚到顶后继续下拉收起面板 | 不确定。现在只有把手和标题能拖（`env/sheet.go:244`）。做不到就保持现状 |
| 进入下一层时高度平滑变化 | 不确定。退路：高度直接变，内容照样滑入 |
| 标签列随最长标签变宽 | 可用 `Context.MeasureText` 自己算，要逐框量一次，未试 |
| 带搜索的选择列表 | 没有现成部件。有 `ComboboxBase`、`PopoverBase` 可拼，要新写一个 `env.Pick` |
| 正文下沿渐隐（免责声明） | 有 `MaskLinearGradient`，未试性能。退路：画一条同底色的渐变 |
| 真正的 alertdialog 角色 | 没核对 MyGo 是否区分，可能只能是 dialog |

### 11. 受影响的测试
**会失败，要跟着改**
- `env/sheet_test.go`：`TestSheetDrag`、`TestSheetInterrupted`、`TestDialogPlaces`、`TestDialogFocus`、`TestSheetTitle`、`TestTextScaleDialogs`、`TestDialogReduceMotion`、`TestAlert`
- `env/dialog_card_test.go` `TestCardInDialog`；`env/dialog_press_test.go` 三个；`env/dialog_ring_test.go`；`env/dialog_text_test.go`
- `env/menu_test.go`：`TestMenuPlace`、`TestMenuGrows`、`TestMenuColors`、`TestSelect`、`TestMenuMore`；`env/button_menu_test.go`
- `env/tokens_test.go` `TestTokenContrast`：要加入深色浮层的三个新值
- 按文字找「完成 / 关闭 / 好 / 返回」的：`proxies/chains_test.go`、`subs/dialogs_test.go`、`subs/aggregate_test.go`、`probe/page_test.go`、`rules/page_test.go`、`settings/cores_test.go`、`capture/body_test.go`、`shell_update_test.go`、`feedback_test.go`、`phone_shared_test.go`、`phone_rules_test.go`、`phone_aggregate_test.go`、`tablet_test.go`、`tablet_sync_test.go`

**可能要改**：`proxies/manual_dialog_test.go`（协议菜单）、`settings/override_list_test.go`、`settings/atrust_test.go`、`settings/keyboard_test.go`、`a11y_test.go`、`look_test.go`、`i18n_test.go`、`long_names_test.go`、`welcome_test.go`、`polish_test.go`。

**应当不变**：`shell_dialogs_test.go` 的排队和「系统代理未恢复不能点掉」；`shell_disclaimer_test.go`（按文字找，文字没改）。新快照名以 `dialog-` 开头。

这份名单是查代码得出的，没有实际改动后跑过。

## 已拍板决策
| # | 决策 | 理由 |
|---|---|---|
| 1 | 手机表单的按钮从标题栏移到底部（用户 2026-12-25）。取代 `DESIGN.md` §5.4 和 [ui-redesign](../ui-redesign/spec.md) 浮层表里的「取消在左上，确认在右上」 | 三端一致；拇指够得着；标题不再被挤 |
| 2 | 深色浮层提亮到 #2A2A2E（用户 2026-12-25，与 [notifications](../notifications/spec.md) 决策 8 是同一件） | 菜单和卡片同色分不开。不同意就按 §3.1 退回 |
| 3 | 「添加节点」菜单从 12 项减到 2 项（用户 2026-12-25） | 协议在表单里选；代价是熟手多点一次 |
| 4 | 长下拉改成带搜索的选择列表，新写一个部件（用户 2026-12-25） | 几十个节点在弹出菜单里找不到 |
| 5 | 「同步文件夹中已有配置」改成先选再继续（用户 2026-12-25） | 误点覆盖文件的代价大；代价是多点一次 |
| 6 | 新版本弹窗的「前往发布页」放进内容（用户 2026-12-25）。取代 [update-notes-dialog](../update-notes-dialog/spec.md) 的三个按钮 | 手机放不下三个；它不是主要动作 |
| 7 | 反馈预览步从三个按钮减到两个（用户 2026-12-25）。取代 [ui-redesign](../ui-redesign/spec.md) 决策 39 | 「返回修改」本来就是返回 |
| 8 | 免责声明标题前加应用图标，文字不变（默认，可改） | 第一次打开时先看到是谁 |
| 9 | 最多两个按钮；只有 agent 授权保留三个（默认，可改） | 它只在桌面有，三种回答都要直接看到 |
| 10 | 表单宽度固定，不随窗口变宽（默认，可改） | 现在大窗口里一行输入框有 800 宽 |

## 开放问题
| # | 问题 | 不决定时的默认 |
|---|---|---|
| 1 | 内容滚到顶后继续下拉能否收起面板 | 做不到就只从把手和标题拖，和现在一样 |
| 2 | 进入下一层时高度能否平滑变化 | 高度直接变，内容照样滑入 |
| 3 | 新增文案的英、日、韩译文 | 按草译上线，之后请母语者核对 |

## 验收标准
- [ ] `TestDialogButtonsAtBottom`：三端所有表单和确认框的按钮都在内容下方；手机竖屏贴底，键盘弹出时贴着键盘
- [ ] `TestDialogMaxTwoButtons`：除 agent 授权外没有第三个按钮
- [ ] `TestDialogCloseWords`：弹窗里不再有「关闭」「好」「完成」按钮
- [ ] `TestDiscardOnlyWhenChanged`：没改动时点遮罩、下拉、Esc、返回直接关；有改动才问，按钮是「继续编辑 / 放弃」，默认焦点在继续编辑
- [ ] `TestDialogBusyAndFail`：处理中不能关；失败后内容不变，原因在按钮上方，可重试
- [ ] `TestPick`：能搜索、单选、多选，键盘可用；超过 8 项或长度不定的下拉都用它
- [ ] `TestDangerFocus`：危险确认默认焦点在取消，未聚焦时 Enter 无效
- [ ] §8 清单逐项核对，报告里列出每一项的结果
- [ ] 触屏点击范围不小于 44；深浅两套和高对比度过对比度测试
- [ ] 快照覆盖三端深浅色；360 宽、横屏、键盘、1.6 倍字号、四种语言没有溢出；与设计稿对照
- [ ] 「系统代理未恢复」仍不能点掉；免责声明的文字与主分支一字不差
- [ ] `go test ./internal/view/... ./internal/i18n` 通过
- [ ] iOS 模拟器和安卓真机上走一遍：导入订阅、添加节点、新建链路、危险确认、免责声明

## 完成情况
2026-12-29 对照代码、测试和提交记录核对，代码已落地。任务卡等过程文件已删除，需要时查 Git 历史：`git show c2610ddc:specs/dialogs/`。

- 没有记录：§8 清单逐项核对的结果；iOS 模拟器和安卓真机走查。
- 与本文不同：`TestDialogMaxTwoButtons`、`TestDialogCloseWords` 已合并为 `TestDialogButtons`；「更新内核？」确认框已去掉，改走授权流程。
