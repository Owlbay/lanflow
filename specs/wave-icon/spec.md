# 应用图标和菜单栏图标换成立体三道波浪
状态：已完成，遗留和没验证的见文末「完成情况」

> 参考稿已从仓库删除，在 Git 历史里：`git show 0fb242c7:specs/wave-icon/refs/draw.py`（应用图标的画法和全部参数，不参与构建），同一目录还有 `icon-light.png`、`icon-dark.png`（应用图标定稿样子）、`menubar.png`（菜单栏各状态）。图与本文不一致时以本文为准；参数现在以 `scripts/icon/waves.go` 为准。
> 以下代码路径省略 `internal/`。

## 目标
把标志从家燕换回三道波浪，并画出立体感：应用图标是白色（深色外观下是深灰）底板上三根有明暗的圆管，底板带一圈轻投影；菜单栏图标是同形的扁平三道波浪。

做完后：
- Dock、任务栏、iOS 主屏幕、安卓启动器和小组件、「关于」和「设置 › 主题配置」里看到的都是波浪。
- 菜单栏（托盘）、安卓通知和快捷开关是同一形状的单色波浪，状态靠哪几道是实的来区分。

例子：系统是深色外观，Dock 里是深灰底板上三道由白到灰的波浪；打开系统代理，菜单栏的三道波浪全部变实；只开内核时只有中间一道是实的。

背景：
- 三道波浪是 0.1.x 的标志（[Owlbay/lanflow#60](https://github.com/Owlbay/lanflow/pull/60)，蓝底白色扁平波浪，与当时的菜单栏图标同形）。
- [Owlbay/lanflow#169](https://github.com/Owlbay/lanflow/pull/169) 换成黑白立体家燕，同时建立了现在的生成流程（深浅两份源图、`Assets.car`、iOS 深色版、安卓自适应图标）。本次沿用这套流程，只换图形。
- [Owlbay/lanflow#187](https://github.com/Owlbay/lanflow/pull/187) 加了应用图标的 5 种配色，由深色版的底板着色得到。

## 非目标
- 不改名称，仍是 Lanflow；不恢复蓝色底板。
- ~~不改「主题配置」里图标配色的种类和选法~~（2026-12-29 取消，见 §6）。
- 不改菜单栏图标旁的网速、流量图、标题，不改快捷面板。
- 不改 `mygo.json` 的键、`scripts/build-ios.sh` 的流程：产物路径不变，它们不用动。
- 不改 `docs/history/` 里的原型和已完成的旧 spec（`specs/tray-panel` 里写的「燕子图标」保留原样）。
- 不重拍 README 和 `docs/images/` 的截图，不管仓库外的素材（发布页、应用商店）。
- 不写更新日志：项目在发版提交里补 `CHANGELOG.md`，本次只在文末给出建议文案。

## 约束
- MyGo v0.11.1，不升级。图标只用它的渲染器画得出的东西：路径、描边、线性和径向渐变、`fill-opacity`、`stroke-opacity`，不用滤镜、蒙版、裁剪路径。`scripts/icon` 现有的 `Unsupported()` 检查必须保留。
- 应用图标、菜单栏图标、安卓小组件和通知是品牌色，不跟主题色（`DESIGN.md`、`specs/appearance` 决策 7）。
- macOS 菜单栏图标是模板图标（`view/tray.go` 的 `SetIcon(..., template)`）：系统只用它的透明度再自己着色，所以菜单栏图标只能是单色扁平的，立体只做在应用图标上。
- 着色版（`scripts/icon` 的 `paint`）要求深色底板的每个 `stop-color` 都是纯灰，并以 `0x2c`、`0x6a` 为中、亮两个基准。深色底板的颜色变了，这两个基准要跟着核对。
- iOS 图标铺满到边由系统裁圆角；macOS 26 的图标只交前景层，底板和投影由系统画。这两处不带底板外投影。
- `Assets.car` 要在 macOS 上用 Xcode 26 以上的 `actool` 编译；编译结果与源文件一起提交。
- 安卓通知小图标只能是透明底上的一个白色形状，带底板会被状态栏填成方块（`platform/tunnel/android/widget_test.go` 的 `TestNoticesUseMark`）。
- 开发机上不启动 Mac 版，不开 TUN、系统代理、内核；用离屏渲染和测试验证，真实画面在 iOS 模拟器里看。
- 生成的文件与它的源在同一个提交里。

## 设计

### 1. 应用图标的图形
画布 1024，底板 824，位置和轮廓不变。三层，自下而上：

| 组 `id` | 内容 | 来源 |
| --- | --- | --- |
| `shadow` | 底板的外投影 | 新增 |
| `base` | 底板 | 现有两份 `<g id="base">` 原样保留（深色见开放问题 1） |
| `waves` | 三道波浪和它们落在底板上的投影 | 新增，取代 `swallow` |

**波浪**：中线 y = 368、512、656，x 从 260 到 764，路径 `M260 y c85.5-67.5 166.5-67.5 252 0 s166.5 67.5 252 0`，线宽 63，圆头。这是 #60 的原形状，不改。

**立体感**：每道波浪是一根圆管，光从左上来；三道离底板的高度递减（34、26、19），上面一道最高、投影最长、颜色最重。浅色版三道由近黑到浅灰，深色版由白到灰。颜色、层数、偏移全部以 `refs/draw.py` 的「定稿参数」为准。

**底板外投影**（轻阴影）：一层大而淡的（向下偏移 20，扩散 36，最深处约 26%），一层贴边的（偏移 3，扩散 5，约 10%）；颜色 `#111111`，深色版用 `#000000`、34% 和 13.6%。以底板边缘为中心渐隐，不出现硬边。

没有滤镜，所以圆管的明暗和所有投影都是一叠描边或一叠轮廓，每层加一点（`refs/draw.py`）。

### 2. 生成流程
`go run ./scripts/icon` 仍是唯一入口，一次生成全部文件。变化：

- 波浪、波浪投影、底板外投影由 `scripts/icon` 按参数画出来（Go），不再手写在 SVG 里。`icon.svg`、`icon-dark.svg` 变成生成物，照旧提交。
- 底板是手工维护的片段，从现有两份文件的 `base` 组原样取出，各存一个文件（文件名由实现者定，放在 `scripts/icon/`）。
- 组名 `swallow` 改为 `waves`，`AppIcon.icon/icon.json` 里的图层名同改。

```mermaid
flowchart LR
  P[底板片段<br/>浅色 / 深色] --> G[scripts/icon]
  K[波浪与投影的参数] --> G
  G --> S[icon.svg / icon-dark.svg<br/>shadow + base + waves]
  S --> A[带外投影<br/>resources/icon.png<br/>applogo/system-*.png]
  S --> B[不带外投影，裁掉边距<br/>applogo/icon-*.png<br/>安卓小组件标志]
  S --> C[只有 waves<br/>Assets.car 的图层<br/>安卓启动器前景]
  S --> D[铺满底色 + waves<br/>ios-light / ios-dark]
```

各产物的组成：

| 产物 | 像素 | 组成 |
| --- | --- | --- |
| `resources/icon.png` | 1024 | 浅色：`shadow` + `base` + `waves` |
| `view/applogo/system-*.png`（8 个里除默认外的 7 个） | 512 | `shadow` + `base` + `waves`；着色版是深色版的底板着色 |
| `view/applogo/icon-*.png` | 192 | `base` + `waves`，裁掉边距，不带 `shadow` |
| 安卓小组件 `ic_lanflow_logo.png` | 144 | 浅色 `base` + `waves`，裁掉边距，不带 `shadow` |
| `scripts/icon/out/ios-light.png`、`ios-dark.png` | 1024 | 底板第一个渐变铺满 + `waves` 放大 1024/824，不带 `shadow` |
| `scripts/icon/out/android-foreground.png` | 1024 | 浅色 `waves`，缩放 0.88 |
| `scripts/icon/out/AppIcon.icon/Assets/light.svg`、`dark.svg` | — | `waves` 放大 1024/824 |
| `scripts/icon/out/Assets.car` | — | 由 `AppIcon.icon` 编译 |

### 3. 菜单栏图标
画在 18pt 的框里，线宽 1.4，圆头，`fill="none"`：

| 形状 | 路径 |
| --- | --- |
| 上 | `M3.4 6c1.9-1.5 3.7-1.5 5.6 0s3.7 1.5 5.6 0` |
| 上（有圆点时只画左半） | `M3.4 6c1.9-1.5 3.7-1.5 5.6 0` |
| 中 | `M3.4 9.2c1.9-1.5 3.7-1.5 5.6 0s3.7 1.5 5.6 0` |
| 下 | `M3.4 12.4c1.9-1.5 3.7-1.5 5.6 0s3.7 1.5 5.6 0` |

可照抄的实现：`git show 18b97e05:internal/view/trayart/trayart.go`（家燕之前的版本）。

状态（`refs/menubar.png`）：

| 状态 | 上 / 中 / 下 | 附加 |
| --- | --- | --- |
| 已接管（`On`） | 实 / 实 / 实 | TUN 开时整个图标是 TUN 的绿色 |
| 仅内核运行（`Half`） | 淡 / 实 / 淡 | |
| 已停止（`Off`） | 淡 / 淡 / 淡 | |
| 出错（`Error`） | 淡 / 淡 / 淡 | 右上红点：圆心 (14, 4.6)，半径 2.4，`#FF3B30`；上面一道只画左半 |
| 解密中（`Capture`） | 随状态 | 右上同色圆点：圆心 (14, 4.6)，半径 2.1；上面一道只画左半 |
| 等待应答（`Ask`） | 随状态，三道都不动 | 左下空心圆环：圆心 (3.0, 16.0)，半径 1.3，线宽 1.1 |

**淡色的不透明度看栏的深浅**（`Ink.Dark`）：浅色栏 0.34，深色栏 0.38。流量图在非运行状态下的淡色用同一个值。

不变的：TUN 的绿色、Windows 的蓝色和灰色、图标旁文字的颜色、带网速时左侧裁掉的 2px、流量图的位置和尺寸、`Render` 和 `PNG` 的签名、缓存。圆环最左端在 1.15pt（2.3px），在裁掉的 2px 以内没有东西。`SVG` 在包外没有调用方，签名可以加参数。

### 4. 安卓通知和快捷开关图标
`ic_notif_vpn.xml`、`ic_tile_vpn.xml`：24dp 视口里的一条 `<path>`，`pathData` 里是 §3 的上、中、下三段，`strokeColor="#FFFFFFFF"`、`strokeWidth="1.4"`、`strokeLineCap="round"`，不填充；外层 `group` 的缩放和位移沿用现在的值（1.18，1.38，1.62），波浪在视口里居中。两个文件内容相同。

### 5. 文档
- `docs/development.md` 的图标一段：家燕改为波浪，源文件和生成物的说明按 §2 更新。
- `docs/design.md` §7 的「图标」一段：按 §3 的状态表重写，加上淡色随栏深浅的两个值。

### 6. 移除彩色配色（2026-12-29 加上）
应用图标只有浅色和深色两版，去掉蓝、青、紫、红、橙。取代上面非目标里的一条、约束里关于 `paint` 的一条、§2 表里的着色版和决策 14。

- `view/applogo`：`Looks` 是默认、`light`、`dark`；删掉 10 张彩色图（`icon-` 和 `system-` 各 5 张）。`Set` 收到已经没有的名字时回到默认，这是现有行为，补一个测试守住。
- `scripts/icon`：删掉着色（`tints`、`tinted`、`paint` 和只为它存在的常量、正则）。
- 「设置 › 主题配置 › 应用图标」：三个选项。`logoNames` 去掉 5 个颜色名；只剩它用的翻译条目（红色、橙色）一并删掉，主题色还在用的（蓝色、青色、紫色）保留。
- 文档：`docs/design.md` 设置表里「应用图标（仅桌面）」一行、`docs/features.md` 里「应用图标配色（桌面）」、`docs/development.md` 图标表里 `applogo` 一行。`specs/appearance` 和已发布版本的更新日志是历史，不改。

## 已拍板决策
| # | 决策 | 理由 |
| --- | --- | --- |
| 1 | 应用图标、菜单栏图标、安卓通知 / 快捷开关 / 小组件全部从家燕换成三道波浪 | 用户决定 |
| 2 | 用黑白立体版，不用蓝色立体版 | 用户看过两版后选定；也能直接接上现有的深浅切换和着色 |
| 3 | 底板加轻阴影（偏移 20、扩散 36、约 26%） | 用户在轻、重两档里选定；白底板在白色背景上要靠它显出边缘 |
| 4 | 深色栏的淡色波浪调亮到 0.38，浅色栏保持 0.34 | 用户选定「灰度 118」一档：白色墨水在 `#242426` 的栏上 0.38 显示为 119 |
| 5 | 菜单栏图标保持扁平，不做立体 | macOS 模板图标只有透明度有效 |
| 6 | 波浪的形状沿用 #60 的原路径，应用图标和菜单栏图标同形 | 换回来的是用户认得的那个标志 |
| 7 | 菜单栏各状态的画法沿用家燕之前的规则：全实 / 中间实 / 全淡 | 已上线用过；三道波浪刚好对应「全部接管、只有内核、停止」 |
| 8 | 底板外投影只进 `resources/icon.png` 和 `applogo/system-*.png`；裁掉边距的图、iOS、安卓前景、macOS 26 图层都不带。默认，可改 | 裁边的图会把投影切出硬边；iOS、安卓、macOS 26 的底板由系统画，投影也归系统 |
| 9 | 波浪由 `scripts/icon` 按参数画，`icon.svg`、`icon-dark.svg` 是生成物。默认，可改 | 立体感是几十层描边叠出来的，手改 SVG 不现实；调明暗只改参数 |
| 10 | 等待应答的圆环缩小并下移到 (3.0, 16.0)、半径 1.3、线宽 1.1，不裁波浪。默认，可改 | 现在的位置会贴上下面一道波浪；不动波浪才符合「加圆环不改原图」（`TestAskRing`）。x 取 3.0 是为了不被带网速时的左侧裁边切到（2026-12-29 由 2.4 更正） |
| 11 | 淡色随栏深浅的规则对 macOS、Windows、Linux 一样。默认，可改 | 一条规则；现有代码已按栏的深浅取 `Ink` |
| 12 | 安卓通知图标是一条描边路径，`TestNoticesUseMark` 改成检查「一条白色路径、没有底板」。默认，可改 | 测试要保护的是「没有底板」，不是「必须填充」 |
| 13 | 安卓启动器前景缩放 0.88（家燕是 0.78）。默认，可改 | 波浪比家燕窄，0.88 时仍在自适应图标直径 61% 的安全圆内 |
| 14 | ~~配色版继续由深色版的底板着色得到，种类不变~~ 被决策 15 取代 | |
| 15 | 去掉应用图标的 5 种彩色配色，只留浅色和深色 | 用户看过彩色版后决定（2026-12-29） |
| 16 | 「应用图标」一行保留，选项是默认（随深浅色）、浅色、深色。默认，可改 | 「只保留黑白」指去掉彩色；固定用浅色或深色仍然有用 |
| 17 | 不迁移已存的选择：存着彩色配色的，按默认显示，文件里的旧值不动。默认，可改 | `applogo.Set` 对不认识的名字本来就回到默认；不为一个只属于本机的外观设置写迁移 |

## 开放问题
| # | 问题 | 不决定时的默认 |
| --- | --- | --- |
| 1 | 深色应用图标用哪一版。用户说现稿「不太好」，已出两个备选，还没选 | 备选 1：底板不变，三道波浪更亮更接近、投影减轻（`refs/icon-dark.png`）。选备选 2（石墨灰底板）的话，底板要写成纯灰，`paint` 的两个基准和 `icon.json` 的深色填充要一起改 |
| 2 | `actool` 编译描边 SVG 的效果是否与离屏渲染一致，没试过 | 先交 SVG；不一致就把 `waves` 渲染成 1024 的 PNG 作图层 |
| 3 | 「关于」「主题配置」、免责声明里的图标要不要也带底板外投影 | 不带（决策 8） |
| 4 | 32 像素以下，浅色版波浪的投影偏重 | 不单独处理，各尺寸用同一套参数 |
| 5 | 深色栏 0.38 对 Windows 深色任务栏是否也合适，没在 Windows 上看过 | 用同一个值（决策 11） |

## 验收标准
- [ ] 运行 `go run ./scripts/icon`，期望退出码 0，没有「does not draw」；提交后再运行一次，`git status --short` 无输出（macOS 且有 Xcode 26 时）
- [ ] 打开 `resources/icon.png` 与 `refs/icon-light.png`、`internal/view/applogo/system-dark.png` 与 `refs/icon-dark.png`，期望看不出差别
- [ ] 打开 `internal/view/applogo/icon-light.png`，期望四边没有被切断的灰色投影
- [ ] 运行 `ls internal/view/applogo/*.png`，期望只有 `icon-light`、`icon-dark`、`system-light`、`system-dark` 四张
- [ ] 运行 `git grep -n -E 'tints|type tinted|paint\(' -- scripts/icon` 和 `git grep -n -E '"(blue|red|orange)"' -- internal/view/applogo internal/view/settings/theme.go ':!*_test.go'`，期望都无输出
- [ ] 运行 `TRAY_PREVIEW=<一个 .png 路径> go test -run TestPreview ./internal/view/trayart/`，打开生成的图，期望各状态与 `refs/menubar.png` 一致
- [ ] 运行 `CGO_ENABLED=0 go test -shuffle=on ./internal/view/... ./internal/platform/tunnel/android/`，期望通过
- [ ] 运行 `go vet ./... && go tool mygo vet .`，期望通过
- [ ] 运行 `CGO_ENABLED=0 go test -shuffle=on ./...`，期望通过（依赖内核的测试在本机跳过，由 CI 跑）
- [ ] 运行 `git grep -n -i -E 'swallow|家燕|燕子' -- . ':!docs/history' ':!specs' ':!CHANGELOG.md' ':!internal/netx' ':!internal/platform/sysproxy' ':!internal/view/hotkey'`，期望无输出
- [ ] 用 Icon Composer 的命令行工具渲染 `scripts/icon/out/AppIcon.icon` 的浅色、深色外观（#169 的做法），期望波浪的明暗与 `refs/` 一致
- [ ] 运行 `scripts/build-ios.sh simulator`，装进 iOS 模拟器，期望主屏幕图标是波浪，切换系统深浅后图标跟着变

## 附：更新日志的建议文案
发版时写进「优化改进」：

> 应用图标和菜单栏（托盘）图标换成三道立体波浪；应用图标不再提供彩色配色，之前选了彩色的会回到默认。菜单栏图标三道全实表示已接管流量（开启 TUN 时为绿色），只有中间一道实表示内核运行但未接管，三道都淡表示已停止，红点表示异常。

## 完成情况
2026-12-30 核对：代码已随 #208 合并（合并提交 `0fb242c7`），合并前 CI 五项通过。任务卡和参考稿已删除，需要时查 Git 历史：`git show 0fb242c7:specs/wave-icon/`。

- 验收标准 2026-12-29 逐条跑过，都通过；其中 iOS 一条与写的不同：主屏幕图标跟的是主屏幕的图标样式，不跟系统深浅色（系统自带图标也是这样），是把图标样式选成「深色」验证的。
- 开放问题：1 按备选 1 实现，之后没有再提；2 已验证，Icon Composer 渲染描边 SVG 的明暗正常；3、4 按默认；5 没有在 Windows 上看过，仍用同一个值。
- 没有在真实画面上看过：macOS 的 Dock 和菜单栏、Windows 的任务栏和通知区域、安卓的启动器、通知和快捷开关。
- 安卓通知和快捷开关图标的波浪中心比正中低 0.5dp，没有调。
- 更新日志还没写，发版时用上面的建议文案。
