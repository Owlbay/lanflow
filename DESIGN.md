# Lanflow 视觉规范

> 改动 `internal/view/**` 的任何界面前，先读完本文件。这是硬性规范，不是参考资料。
>
> - **范围**：桌面、平板、手机，浅色和深色，用同一套。
> - **取值只有一处**：[internal/view/env/tokens.go](internal/view/env/tokens.go)。页面只说「用哪一级」，不写颜色、字号、圆角、阴影的数字。下面各表是给人看的，改值时先改 `tokens.go`，再改表。
> - **和 [docs/design.md](docs/design.md) 的分工**：design.md 讲页面、功能和交互（做什么）；本文讲取值和写法（怎么画）。视觉取值以本文为准。
> - **可检查**：`envtest.CheckDesign` 按 §8 检查，越界即失败。

## 1. 原则

1. **可有可无的文字不写**。保留下来的每个字，都必须承担明确的信息或引导作用。盖住这段文字，用户会不会不知道该做什么、看错状态、不清楚后果、找不到东西？都不会就删；会，但能更短就缩短；只在某种状态下有用，就只在那时出现。不能省的：图标按钮的无障碍名称，出错的原因和下一步，不能恢复或会断网的后果，会访问谁、上传什么，单位、格式和取值范围。
2. **三端一套**：同一个动作在三端的位置、名称和结果相同。差别只有尺寸和导航形式。
3. **层次靠底色差和很轻的阴影**：灰底、白卡。深色下卡片比底色亮一层，用顶部一线高光代替阴影。平时不给卡片描边。
4. **主次分明**：一页最多一个主按钮。颜色只用来说明状态和重点，不做装饰。
5. **状态配文字**：状态色旁边始终有文字，不只靠颜色区分。
6. **照顾系统设置**：减少动态效果、增强对比度、放大文字都生效。

## 2. 颜色

浅色、深色各一套固定值，不跟随系统强调色。页面从 `env.Tokens(c)` 取；没有 `ui.Context` 的地方（托盘）用 `env.TokensFor(深色, 增强对比度)`。

颜色分三组：

| 组 | 令牌 | 随主题颜色变 |
| --- | --- | --- |
| 强调色 | `Accent`、`OnAccent`、`AccentText`、`AccentSoft`、`Ring`、`Focus`、`Selection` | 是，取值在 `tokens.go` 的 `accents`，用户在「设置 › 主题配置」里选 |
| 底色 | 页面、卡片、文字、分隔线、阴影、地图 | 否 |
| 固定色 | 状态、路由、下载、上传、直连、拒绝、搜索命中 | 否：颜色的含义不随喜好变 |

`Main` 和默认的 `Accent` 同值，但不是一回事：表示流量用 `Main`，表示可点、选中、打开用强调色，不然换主题颜色后会错。应用图标、托盘和菜单栏图标、安卓小组件和通知是品牌色，不随主题颜色变；电脑上的应用图标可以在「主题配置」里另选配色（`internal/view/applogo`）。

| 名称 | 用途 | 浅色 | 深色 |
| --- | --- | --- | --- |
| `Bg` | 页面底、侧栏底 | #F2F2F4 | #111113 |
| `Card` | 卡片、页头次按钮 | #FFFFFF | #1D1D20 |
| `Track` | 凹槽、行内次按钮、输入框、图标方块底 | #EDEDF0 | #2A2A2E |
| `Hair` | 卡片内的行分隔线 | #EEEEF1 | #28282C |
| `Line` | 需要更明显的结构线 | #E3E3E7 | #323237 |
| `Text` | 正文 | #1B1B1F | #F3F3F5 |
| `Muted` | 说明、表头、单位 | #66666E | #A0A0A9 |
| `Nav` | 未选中的导航文字和图标 | #4B4B53 | #C2C2CA |
| `Accent` | 主按钮、开关打开、选中环（`Ring`） | #2B66F0 | #2F69F2 |
| `AccentText` | 强调色文字、链接、键盘焦点环（`Focus`） | #1F55D6 | #8AB0FF |
| `AccentSoft` | 强调浅底 | #E9F0FE | #1E2B4C |
| `Selection` | 选中文字时叠加 | rgba(43,102,240,.20) | rgba(47,105,242,.40) |
| `Main` | 主路由、下载、用量条、占比条 | #2B66F0 | #5B8CFF |
| `Up` | 上传、第二条路由 | #5F2E9E | #C9ADFF |
| `Routes` | 第三、四、五条路由 | #CB45AB / #078577 / #A05A08 | #D8529F / #2FB8A6 / #E8A33C |
| `Direct` | 直连 | #B4B4BD | #6B6B76 |
| `Reject` | 拒绝 | #E0403F | #F0605E |
| `Other` | 统计里合并的「其他节点」和未知出口 | #4B4B53 | #E4E4EA |
| `Ok` / `OkText` / `OkSoft` | 正常：点 / 文字 / 标签底 | #2FAE5B / #1C7A3E / #E5F5EA | #3CC46E / #77DB9B / #18301F |
| `Warn` / `WarnText` / `WarnSoft` | 注意 | #E5932A / #8A5109 / #FCF1DF | #F0A63E / #F2BF75 / #36291A |
| `Bad` / `BadText` / `BadSoft` | 错误 | #E0403F / #B3282B / #FCEAEA | #F0605E / #F79C9A / #3B2122 |
| `BadFill` | 危险按钮的底 | #D03434 | #CF3B3B |
| `Off` | 开关关闭、空心点 | #D3D3DA | #45454C |
| `Thumb` | 分段控件的滑块 | #FFFFFF | #46464D |
| `Selected` | 侧栏选中项的底 | #E4E4E9 | #34343A |
| `Hover` | 悬停时叠加 | rgba(20,20,30,.045) | rgba(255,255,255,.035) |
| `FillHover` | `Accent`、`BadFill` 悬停时叠加 | rgba(0,0,0,.10) | rgba(0,0,0,.10) |
| `Scrim` | 对话框、弹层后面的压暗 | rgba(20,20,28,.32) | rgba(0,0,0,.55) |
| `Toast` | 提示条底 | #232327 | #3A3A40 |
| `OnAccent` / `OnDanger` / `OnToast` | `Accent` / `BadFill` / `Toast` 上的文字 | #FFFFFF | #FFFFFF |
| `Float` | 浮层底：菜单、对话框、底部面板、选择器 | #FFFFFF | #2A2A2E |
| `FloatSunk` | 浮层里的下沉块：代码、长文字、分组 | #F2F2F4 | #1D1D20 |
| `FloatTrack` | 浮层上的按钮底 | #EDEDF0 | #3E3E44 |
| `FloatHair` | 浮层里的分隔线 | #EEEEF1 | #3A3A40 |
| `FloatField` | 桌面浮层里的输入框底（同浮层底） | #FFFFFF | #2A2A2E |
| `SunkHair` | 分组块里的分隔线 | #E3E3E7 | #323237 |
| `SunkTrack` | 分组块里的按钮、国家标 | #FFFFFF | #3E3E44 |
| `BannerTrack` | 横幅上的按钮底 | #FFFFFF | rgba(255,255,255,.13) |
| `FloatLine` | 浮层里框住内容的线（`env.Edge`，浅色同 `Line`） | #E3E3E7 | #3E3E44 |
| `FloatSelected` | 浮层里列表的选中行（浅色同 `Selected`） | #E4E4E9 | #414148 |
| `Placeholder` | 输入框的占位文字 | #66666E | #A0A0A9 |
| `Mark` / `MarkText` | 搜索命中：底 / 文字 | rgba(229,147,42,.35) / #1B1B1F | rgba(240,166,62,.35) / #F3F3F5 |
| `ImageGround` | 图片预览的衬底 | #808087 | #808087 |
| `Knob` / `KnobIcon` / `KnobMuted` | 开关的圆钮 / 上面的电源图标 / 转圈 | #FFFFFF / #4B4B53 / #66666E | #FFFFFF / #4B4B53 / #66666E |
| `Sea` / `Grid` / `Land` / `Rim` | 出口图：海 / 经纬线 / 陆地 / 地球边缘 | #F3F5F9 / #E6EAF1 / #D8DEE9 / #D3DEF5 | #1A1C22 / #262932 / #30343F / #3A4358 |

规则：

- **文字用 `*Text`、`Text`、`Muted`、`Nav`，强调底、危险底、提示条上用 `On*`；点、图标和填充用原色，标签底用 `*Soft`**。小号文字的对比度不低于 4.5:1，由 `TestTokenContrast` 计算，每种主题颜色、悬停时、增强对比度下都算；路由颜色、选中环和焦点环不低于 3:1。
- **`Selected` 上只放 `Text` 或 `Nav`**，滑块 `Thumb` 上只放 `Text`。有几种组合不到 4.5:1，不要这样放。浅色：

  | 文字 | `Selected` | `Track` 悬停时 | `Bg` 悬停时 |
  | --- | --- | --- | --- |
  | `Muted` | 4.49 | 4.45 | 4.65，可用 |
  | `OkText` | 4.25 | 4.20 | 4.40 |

  浅色的 `FloatSunk` 就是 `Bg`，上表 `Bg` 那一列同样适用。深色有两种：`Muted` 放在选中且悬停的行上，4.29；`Muted` 放在 `FloatTrack`、`SunkTrack` 上，约 4.1，这两种底上只放 `Text`。其余文字与底色的组合，浅色、深色、悬停时都达标。`Placeholder` 只放在 `Card`、`Track`、`FloatField` 和 `FloatSunk` 上。
- **浮层**：浮在内容上的一律用 `Float` 打底，深色里比卡片亮一级。浮层里分两层：浮层本身，和下沉进去的块（`env.Sunk`，`FloatSunk` 底，圆角 `SunkRadius`；对话框里的 `env.Card` 就是它）。输入框、分段、进度条和方块用 `env.Groove`：页面上是 `Track`，下沉块里是 `FloatField`，深色的浮层上是 `FloatSunk`（深色的 `Float` 与 `Track` 同色）。分段控件例外：浅色下沉块里的槽用 `Track`，因为 `FloatField` 与滑块同为白色（增强对比度时两者都有描边，不换）。次按钮在下沉块里用 `SunkTrack`，在浮层上写成 `OnCard` 的用 `FloatTrack`。行间线用 `env.CardHair`（下沉块 `SunkHair`，页面 `Hair`），直接画在浮层上的用 `FloatHair`。不要在浮层里直接写 `Track`、`Hair`、`Line`、`Selected`。提示条还没改，仍用 `Toast`。
- **延迟**：≤300 用 `OkText`，301–800 用 `WarnText`，>800 或「超时」用 `BadText`，「未测」用 `Muted`。
- **路由配色**：主路由 `Main`，第二条 `Up`，第三条起依次用 `Routes`；直连永远用 `Direct`，拒绝用 `Reject`，「其他节点」用 `Other`：两者在图里相邻，不能都是相近的灰，由 `TestRouteOtherStandsApart` 检查；`TestRouteColorsApart` 两两比较，并模拟红绿色弱。一律用 `env.RouteColorsFor(主题, API.ExitRoutes(), 其他节点…)` 取：传入同一份出口，同一个节点在概览、连接、统计里颜色才相同。
- **主题**：`c.Theme()` 的字段由令牌填好，MyGo 自带控件因此也是这套颜色。注意名称差别：`Theme.AccentText` 是强调底上的白字，`Tokens(c).AccentText` 是强调色的文字。
- **选中文字**：`Selection` 是半透明的 `Accent`，输入框和可选中的文字直接叠加。代码编辑器和差异用 `env.CodeTheme`，选区是不透明的：

  | 编辑器选区 | 浅色 | 深色 |
  | --- | --- | --- |
  | 有焦点 | #D5E0FC | #1D346C |
  | 没有焦点，或查找栏的当前结果 | #DDE6FD | #1A2C56 |

  不透明是为了盖住底下的增删高亮和搜索命中：叠在一起时语法颜色最低只有约 3:1。选区里每种语法颜色不低于 4.5:1，选区和底色也要一眼分得开，由 `TestTokenContrast` 和 `TestCodeSelected` 检查。
- **颜色只露出一部分时**（垫在底下、变淡、叠在别的颜色上），比例用 `env.Fade*`，不在页面里写数字。
- **增强对比度**：平时只靠底色差分开的东西，都要有看得见的线。`Muted` 变为 `Text`；卡片、分段、菜单、对话框、输入框，以及选中的行、分组、侧栏项加 1px 描边（`Outline`、`OutlineWidth`，表格的选中行用 `env.ChosenCell`）；出口图加海岸线；开关加 1.5px 内描边（`SwitchOutline`）；选中环由 2px `Accent` 变为 3px `Text`（`Ring`、`RingWidth`）；`Direct`、`Off`、`Line`、`Hair`、`FloatHair`、`SunkHair` 都变为 #888891（深色 #787881），浅色的 `Ok` 变为 #258F4C、`Warn` 变为 #B06F12。宽度平时为 0，画之前不用另外判断。
- **按颜色缓存的东西**，缓存键用 `env.Tokens(c)` 的指针，不只看深浅：换主题颜色、开关增强对比度时它也变。

**主题只在窗口的一处注入**：`env.ApplyTheme(c, 形态)`。外壳和托盘面板已经调用；单独构建页面的测试用 `envtest.Themed(形态, page.View)` 包一层。

**可选的主题颜色**（`Fill`，浅色 / 深色；其余取值见 `tokens.go`）：

| 名称 | `ID` | 浅色 | 深色 |
| --- | --- | --- | --- |
| 蓝色（默认） | 空串 | #2B66F0 | #2F69F2 |
| 天蓝 | `sky` | #0B74B8 | #0D78BE |
| 青色 | `teal` | #017F7F | #0A8282 |
| 靛蓝 | `indigo` | #5B55E0 | #6661E8 |
| 紫色 | `purple` | #904BE4 | #934FE8 |
| 梅紫 | `plum` | #9D3F95 | #AA479F |

**加一种主题颜色**：

1. 在 `tokens.go` 的 `accents` 末尾加一项，再到 `internal/view/settings/theme.go` 的 `accentNames` 给它起名（四种语言都要有）：

   ```go
   {
       ID:    "名称",
       Light: accentSet{Fill: 按钮底, OnFill: 底上的字, Text: 强调文字, Soft: 强调浅底},
       Dark:  accentSet{…},
   },
   ```

   `ID` 不能重复，空串是默认的蓝色。浅色、深色都要给；`Ring`、`Focus`、`Selection` 和增强对比度的四份颜色由代码算出。
2. 跑 `go test ./internal/view/env`。看不清的组合会列出对比度和要求，照着调颜色，不改测试。
3. 避开绿、橙、红、粉：和状态色、拒绝太像。

## 3. 字号

默认是系统字体（macOS、iOS 为 SF Pro，Windows 为 Segoe UI Variable），用户可以在「设置 › 主题配置」换成设备上装的字体，缺的字由系统字体补。应用不附带字体。日志和 YAML 用系统等宽字体。写法是 `env.Text(c, env.TextBody, s)`。

| 级别 | 用途 | 桌面 | 平板 | 手机 | 字重 |
| --- | --- | --- | --- | --- | --- |
| `TextTitle` | 页标题 | 24 | 28 | 32 | 700 |
| `TextHero` | 概览当前节点名 | 24 | 24 | 24 | 600 |
| `TextNumber` | 卡片里的关键数字，一张卡最多一个 | 26 | 26 | 26 | 600 |
| `TextNumberLarge` | 下载、上传速度 | 30 | 30 | 30 | 600 |
| `TextSection` | 分区标题 | 14 | 17 | 17 | 600 |
| `TextDialog` | 对话框标题 | 17 | 17 | 17 | 600 |
| `TextBody` / `TextBodyStrong` | 正文、控件文字 / 行的主文字 | 13 | 15 | 17 | 400 / 500 |
| `TextControl` | 按钮 | 13 | 15 | 17 | 500 |
| `TextSegment` | 分段控件 | 13 | 15 | 15 | 500 |
| `TextCaption` | 说明、表头、单位 | 12 | 13 | 13 | 400 |
| `TextMini` | 标签、图表刻度，最小一级 | 11 | 11 | 11 | 500 |
| `TextTabBar` | 底栏文字，不放大 | 11 | 11 | 11 | 500 |
| `TextCode` | 图标方块里的地区码，不放大 | 10 | 10 | 10 | 600 |

- **会刷新的数字**用 `env.Num`，它加上等宽数字，刷新时不跳动。
- **放大文字**：字号已乘以倍数，不要自己再乘：平时是系统的（1–2），用户在「主题配置」自定义后是用户的（0.8–2，`env.MinTextScale`、`env.MaxTextScale`）。单行文字用 `env.OneLine` 包一层，放大后改为换行；节点名和链路用 `env.NodeName`，放不下时省略中间，保住开头和末尾的编号，不是界面元素的文字用 `env.CutMiddle`。行高随文字长，不写死高度。`env.TextScale(c)` ≥ 1.5 时并排的小卡改为单列。
- 自绘文字（图表刻度）用 `env.TextStyle(c, 级别)` 取字号和字重。

## 4. 尺寸

### 4.1 控件、圆角和图标

从 `env.Sizes(c)` 取，随形态变化。

| 项 | 字段 | 桌面 | 平板 | 手机 |
| --- | --- | --- | --- | --- |
| 控件高（按钮、分段、搜索框） | `Control` | 32 | 44 | 44 |
| 按钮左右内边距 | `ButtonPad` | 14 | 20 | 20 |
| 卡片 / 节点卡圆角 | `CardRadius` / `NodeRadius` | 18 / 16 | 24 / 20 | 24 / 20 |
| 菜单圆角 / 菜单项高 | `MenuRadius` / `MenuItem` | 14 / 34 | 18 / 44 | 18 / 44 |
| 对话框圆角 | `Dialog` | 22 | 22 | 30 |
| 输入框圆角 / 高 | `FieldRadius` / `Field` | 10 / 36 | 14 / 44 | 14 / 48 |
| 图标 / 行内图标 | `Icon` / `IconInline` | 16 / 14 | 20 / 20 | 20 / 20 |

浮层和提示的其余尺寸：

| 项 | 字段 | 桌面 | 平板 | 手机 |
| --- | --- | --- | --- | --- |
| 提示卡片、横幅内边距 | `NotePad` | 14 | 16 | 16 |
| 级别图标：圆底 / 图形 | `LevelTile` / `LevelIcon` | 28 / 14 | 32 / 16 | 32 / 16 |
| 对话框内边距：上 / 左右下 | `DialogPadTop` / `DialogPad` | 22 / 22 | 24 / 20 | 24 / 20 |
| 提示卡片宽；手机为上限 | `NoteWidth` | 380 | 440 | 440 |
| 消息面板宽；手机是整页 | `PanelWidth` | 400 | 440 | — |

三端相同的常量：图标与文字 `env.NoteGap`（10），标题与说明 `env.NoteTitleGap`（2，手机和平板的对话框用 `env.DialogTitleGap` 6），文字与按钮行 `env.NoteActionGap`（12，对话框 `env.DialogActionGap` 18），下沉块圆角 `env.SunkRadius`（14）。对话框宽：确认 `env.DialogConfirmWidth` 400（手机 `env.PhoneConfirmWidth` 326），表单 `env.DialogFormWidth` 460，代码和长列表 `env.DialogWideWidth` 680；宽度固定，不随窗口变。提示条改版前，它那几个值还没有用上。

按钮、分段、搜索框、标签和圆点是全圆角：`env.RadiusFull`。手机底部弹层的顶部两角是 `env.SheetRadius`（34），底栏图标是 `env.TabIcon`（23）。圆角刻度：4、8、9、10、14、16、18、20、22、24、30、34、999。

### 4.2 间距

刻度：0、1、2、4、6、8、10、12、14、16、20、24、32。内边距另可用 40、48、64，只给空状态和整页留白。

| 项 | 字段 | 桌面 | 平板 | 手机 |
| --- | --- | --- | --- | --- |
| 页面左右边距 | `PagePad` | 24 | 24 | 16 |
| 卡片之间 | `CardGap` | 14 | 14 | 12 |
| 卡片内边距 | `CardPad`–`CardPadWide` | 16–20 | 20 | 16–20 |

- 由内向外只增不减：行内 4–6，同组 8，卡片内边距 16 起。同一层用同一个值。
- 页面标题、分组、卡片、表格的左边缘对齐同一条线。

### 4.3 行高

| 行 | 字段 | 桌面 | 平板 | 手机 |
| --- | --- | --- | --- | --- |
| 表格行；手机为列表行，至少 | `TableRow` | 44 | 54 | 68 |
| 订阅行，手机至少 | `SubRow` | 74 | 84 | 68 |
| 设置行，至少 | `SettingRow` | 50 | 60 | 60 |
| 日志行 | `LogRow` | 28 | 36 | 随文字（0） |

触控目标不小于 44×44。

### 4.4 窗口和导航

- 桌面窗口默认 1180×780，最小 1000×680（Windows 1000×600）。
- 侧栏：桌面 212，平板横屏 214。平板竖屏是 88 的图标栏，手机是底栏。

### 4.5 阴影

用 `env.Elevate(c, 元素, 层级)`，不自己写。增强对比度时它同时加上描边。

| 层级 | 用在 | 浅色（y、模糊、颜色） | 深色 |
| --- | --- | --- | --- |
| `ElevCard` | 卡片 | 1 2 rgba(18,18,30,.04) + 6 20 rgba(18,18,30,.045) | 顶部内高光 1px rgba(255,255,255,.045) |
| `ElevButton` | 页头白底按钮 | 1 2 rgba(18,18,30,.07) | 顶部内高光 1px rgba(255,255,255,.05) |
| `ElevPopup` | 菜单、对话框、弹层 | 2 6 rgba(18,18,30,.08) + 16 44 rgba(18,18,30,.18) | 1px 描边 rgba(255,255,255,.08) + 18 50 rgba(0,0,0,.6) |

## 5. 控件

页面只摆 `env` 和 `Kit` 的控件，不直接用 `ui.Button`、`ui.PrimaryButton`、`ui.Switch`、`ui.Segmented`、`ui.MenuButton`、`ui.Modal`、`ui.Link`、`ui.Checkbox`、`ui.Progress`、`markdown.View`。需要的东西没有时，先在 `env` 里补一个，不在单个页面里拼。

### 5.1 按钮只有四种

| 种类 | 样子 | 用在哪 |
| --- | --- | --- |
| 主 | 蓝底白字 | 一页最多一个，放页头最右；对话框的确认 |
| 次 | 页头白底带影，卡片里灰底 | 其余操作 |
| 图标 | 无底，悬停出圆底；手机页头合在一个白色胶囊里 | ⋯、测速、暂停 |
| 危险 | 红底白字 | 只在确认框里 |

图标按钮必须有名称，桌面悬停时显示为提示。

### 5.2 其他控件

- **开关**：圆钮位置就是状态。切换中圆钮停在正中并转圈，底色为 `Accent` 的 75%。行内开关桌面 38×23、触控 52×32；连接用的大开关 78×46，一页最多一个。
- **分段**：滑块会滑动，内容直接换，不做过场。手机一行放不下时用可横滑的 `env.SegmentStrip`。
- **滑块**：`env.Slider`，每一档一个刻度点。拖动时只改旁边的示例和数字，松手才生效。
- **下拉按钮**：次按钮右边加一个向下的箭头（`Btn.Chevron`），点开菜单。
- **方块**：行首放国家码、应用图标等的小方块，桌面 28×28。
- **横幅**：`Kit.Banner`（`env.Banner`），`*Soft` 底，没有边框和阴影，圆角 `CardRadius`，内边距 `NotePad`。级别图标不带圆底、带外圈，`Sizes.Icon` 大小，靠第一行：消息 i、需处理 !、失败 ×。级别图标都由 `env.LevelSVG(级别, 尺寸, ringed)` 给出（`done` ✓、`info`、`todo`、`fail`），线宽在实际尺寸上都是 1.8；自带圆底的地方传 `ringed=false`，免得双圈。按钮最多 2 个，主要操作放最后，底色 `BannerTrack`：
  - 桌面、平板、手机横屏：与文字同一行，靠右；放不下时换到下一行靠右。
  - 手机竖屏：文字下面，靠右。
  - 字号 ≥ 1.5 倍：上下排、占满一行、至少高 56，主要操作在上。
  - 页面停留时会出现、消失的横幅用 `env.BannerSlot`：每帧都建，给它自己的 `c.Key`，用 `show` 控制。出现时用 `MotionBanner` 展开高度并淡入，下面的内容跟着移动；消失时收起，内容保持最后一次的；减少动态效果时只淡入淡出；页面打开时已有的不播。不要再在外面套一层随横幅一起出现的容器。
- **对话框和弹层里的卡片**：下沉块（`FloatSunk`，圆角 `SunkRadius`）、没有阴影，`env.Card` 自己判断；里面的行间线用 `env.CardHair`。
- **标签**：`*Text` 的字配 `*Soft` 的底，全圆角。
- **选中**：节点卡用 `Ring` 环加勾。
- **检查结果**：`Kit.Mark(c, kind)`，16×16。正常的轻，有问题的重；旁边仍要有文字。

  | kind | 样子 | 颜色 | 含义 |
  | --- | --- | --- | --- |
  | `green` | 细对勾 | `Ok` | 正常 |
  | `orange` | 实心底叹号 | `Warn` | 注意 |
  | `red` | 实心底叉 | `Bad` | 错误 |
  | `gray` | 空心圈 | `Muted` | 未检测、未知 |
  | `""` | 转圈 | — | 进行中 |

- **输入框**：单行用 `env.Input`，多行用 `env.TextArea`（YAML、脚本片段传 `mono`）。出错时把原因传给 `err`：边变成 1.5px 红边，焦点留在框里；`env.Input` 会在下面写出原因，`env.TextArea` 不写，要自己在下面用 `env.ErrorText` 写。自己拼的字段用 `env.FieldRing` 画边。

其余共用控件：

| 控件 | 什么时候用 |
| --- | --- |
| `env.Link` | 用浏览器打开网址的文字；在应用里做事或跳转的用 `env.LinkText` |
| `env.Checkbox` | 复选框，触控时自动够 44 高 |
| `env.Progress` | 完成了多少、用了多少，默认 `Main` 色；快用完时改 `TextColor`。不知道进度时传负数 |
| `env.ErrorText` | 出错的原因：字段下、表单里、结果处。读屏会立即念出来。对话框提交失败的原因用 `DialogOptions.Err` |
| `env.CodeTheme` | 代码编辑器、差异对比和自绘代码的颜色，每次构建都赋给 `Theme` |
| `env.Markdown` | 显示 Markdown，如更新说明 |
| `env.LongText` | 对话框里很长的只读文字，自己滚动 |
| `env.Frame` | 卡片或对话框里嵌的编辑器、列表、差异框：给它圆角和一圈线。编辑器会盖住自己的边，把线加在外面裁切过的盒子上 |
| `env.Edge` | 只要那圈线的颜色时用，如表头下的线；增强对比度时自动变深 |
| `env.ChosenCell` | 表格选中行在增强对比度下的描边，每格调用一次 |

### 5.3 页头和行

- 页头顺序三端一致：标题在左，然后搜索、次按钮、⋯、主按钮在最右；第二行左边是切换，右边是排序或筛选。页面用 `env.HeaderTools` 列出控件，不自己排。放不下时次按钮从左往右收进 ⋯；搜索框最窄 160（`env.SearchBoxMin`），还不够就收成图标，点开后在标题下面。
- 行尾只放一种东西：开关、箭头、⋯ 或一个次按钮。检测页既有明细又有按钮的行是例外，同时有按钮和箭头。

### 5.4 浮层

| 浮层 | 桌面、平板 | 手机 |
| --- | --- | --- |
| 菜单、下拉选择 | 自绘，从按钮处展开 | 同左，项高 44 |
| 表单 | 居中对话框，宽 460，按钮在右下 | 底部面板，两个按钮等宽贴底 |
| 查看 | 居中对话框，代码和长列表宽 680、可放大，右上 × | 底部面板，右上 × |
| 确认框 | 居中，宽 400，按钮在右下 | 居中，宽 326，两个按钮等宽 |

- 右键（桌面）和长按（触控）等于点该行的 ⋯。菜单里「删除」放最后，红字，上面一条分隔线。
- **对话框的骨架三端一致**：标题左上，内容在中间滚动，按钮在底部。`env.Dialog` 和 `env.Alert`（页面用 `Env.Confirm`）统一画标题、按钮、关闭、拖动、键盘和动效，页面只写内容，不自己画按钮行。
- **按钮**：取消在左，动作在右。放不下，或字号 1.5 倍以上时上下排：动作在上，都占满一行，至少高 56。手机横屏时面板最宽 460，按钮靠右；再弹出键盘、高度不够时，按钮并到标题右侧，标题放不下就不显示，确认按钮的字还放不下就省略，失败原因和附加按钮跟内容一起滚动。平板和手机的其他情形（大字号加键盘）高度不够时，按钮仍上下排在底部，只把失败原因和附加按钮移进内容。危险动作只用在确认框，默认焦点在取消。
- **取消和 × 只有一个**：要回答的给 `DialogOptions.OK`，有「取消」；只看的、改了立刻生效的不给，自动出现 ×。「复制」用 `Copy`，是 × 左边的图标；多出来的动作用 `Menu` 收进 ⋯，或做成内容里的一行。
- **下一层**：同一个面板换内容，用 `Layer` 和 `Back`，标题左边出现返回箭头，不再叠一个对话框。这一层没有 ×；「取消」、箭头、Esc 和安卓返回都回到上一层，点外面和下拉关掉全部。换层后的 400 ms 内，按钮、返回箭头、新一层的内容、点外面和 ⌘/Ctrl+Enter 都不起作用，免得双击点到下一层；Esc、安卓返回和滚动照常。对话框之上最多再有一个确认框，页面仍只压暗一次。
- **处理中和失败**：`OK.Busy` 时按钮转圈并显示 `Working`，其余都不能点、不能关。失败的原因放 `Err`，显示在按钮上方（高度不够时在内容末尾），填的内容不动。
- **滚动和报错**：给了 `OK` 的内容自己滚动，没给的把字段放进 `env.DialogFields`。内容滚动后，标题下和按钮上各出现一条细线。字段的错误由 `env.Input` 显示在该行下面并滚到眼前；接着打字时，正在输入的单行框会滚回来。
- **键盘**：⌘/Ctrl+Enter 都是确认；单行输入里按 Enter 确认要设 `Enter`。桌面和平板打开表单时焦点在第一个输入框；手机不自动弹键盘，只有一个输入框的才弹。
- **手机上点对话框里的按钮和复选框不收键盘**：键盘一收，对话框就移位，手指下的按钮跑掉，这一下会点空。`env.Dialog` 的按钮已处理；字段里的复选框要自己加 `KeepFocus()`。
- 能恢复的删除直接做，用 `Env.Undoable` 给「撤销」；只有不能恢复的才弹确认框。
- 「取消」直接关闭，在下一层是直接回到上一层，都不问，即使设了 `BackLoses`。点 ×、按 Esc、点外面或下拉时，有没保存的修改才问「放弃修改？」，按钮是「继续编辑 / 放弃」（`env.DialogOptions.Unsaved`）。
- **确认框刚出现的 400 ms 内只有「取消」起作用**，免得双击连带确认。接连出现的确认框要各用各的 key（`Env.Confirm` 已处理），焦点才会重新落在「取消」；全部关掉后，`Env.Confirm` 把焦点还给最初打开它的按钮。
- 结果在界面上看得见的不弹提示。

## 6. 动效

时长和曲线是 `env.Motion*`，起止比例是 `env.PressScale`、`MenuScale`、`DialogScale`。

| 动作 | 名称 | 时长与曲线 |
| --- | --- | --- |
| 按下：缩到 96% | `MotionPressIn` / `MotionPressOut` | 60 ms 进，180 ms 出 |
| 开关圆钮 | `MotionSwitch` | 320 ms，cubic-bezier(.3,1.25,.4,1) |
| 分段滑块 | `MotionSegment` | 300 ms，cubic-bezier(.3,1.1,.4,1) |
| 节点选中的勾 | `MotionCheck` | 160 ms，ease-out |
| 菜单：从 94% 和透明开始 | `MotionMenu` | 180 ms |
| 桌面对话框：从 96% 开始 | `MotionDialogIn` / `MotionDialogOut` | 240 ms 进，180 ms 出 |
| 手机弹层；没拉够时 280 ms 弹回 | `MotionSheetIn` / `MotionSheetOut` | 320 ms 进，220 ms 出 |
| 对话框换到下一层：内容从右侧 40 处滑入，高度一起变 | `env.Dialog` 自带 | 240 ms，ease-out |
| 提示条进 / 出 | `MotionToast` / `MotionToastOut` | 300 ms，cubic-bezier(.2,.7,.2,1) / 200 ms |
| 提示条换内容 | `MotionNoteSwap` | 160 ms |
| 横幅展开和收起 | `MotionBanner` | 180 ms |
| 断开后速度曲线压平 | `MotionFlatten` | 500 ms |
| 切换深浅色：新外观从点击处圆形铺满窗口 | `MotionLook` | 450 ms，cubic-bezier(.4,0,.3,1) |

- **可以中途打断**：再次操作时从当前位置去新目标，不等动画放完。
- **切换深浅色**：界面里改外观一律调用 `Env.ChangeLook`，它先换外观再保存，并从点击处铺开；用键盘选的从窗口右上角铺开。系统到点变化、同步、另一个窗口或 agent 改的，以及托盘面板，直接换。以后换主题颜色用同一个动画。
- **过渡不动颜色**：`ui.ElementTransition` 一律加 `Position: true`，否则切换深浅色时这一块的颜色会慢半拍。
- **减少动态效果**：没有位移、缩放、转圈、脉冲，直接到终点，只留淡入淡出；切换深浅色直接换。
- **没有装饰动画**：转圈和呼吸只在真的有事在做时出现，窗口隐藏或进后台时停。新手引导的动画演示要点哪里，不算装饰：放三遍后停住。
- **只重绘**：用 `AnimatePose`，或在 `Draw` 里用 `AnimationFrame`，不每帧重建整个视图。

## 7. 例外

确需写数字或直接用 MyGo 控件时，在同一行行尾写 `// design-ok: 原因`。没写原因也算失败。全项目不超过 25 处；新增前先想能不能用令牌表达。

## 8. 检查

1. **样式检查**：每个页面包在自己的 `design_test.go` 里调用，手机文件同样检查。

   ```go
   func TestDesign(t *testing.T) { envtest.CheckDesign(t, ".") }
   ```

   ```bash
   go test ./internal/view/... -run TestDesign
   ```

   查这些：

   - 颜色：`ui.RGB`、`ui.RGBA`、`ui.Hex`、`ui.Oklch`、`ui.Color{}`（没有颜色写 `ui.Transparent`）、`ui.LightTheme`、`ui.DarkTheme`，以及从 `c.Theme()` 取颜色。
   - 文字用了不是文字类的令牌（只装一个图标的盒子、图标和进度条除外）。
   - `.FontSize`、`.FontWeight`、`.Shadow`、`.InsetShadow`、`.Radius`、`.Alpha`、`.Mix`、`.Opacity` 里的数字，写在 `min`、`max` 里也算；0 可以，后三个的 1 也可以。
   - 刻度外的间距，§5 列的 MyGo 控件，只给测试用的 `TryAccent`。

   只查当前目录，子目录是另一个包，自己调用。`env` 里封装 MyGo 控件的函数在 `envtest/design.go` 的 `designWrappers` 里按名豁免。
2. **颜色**：`go test ./internal/view/env -run 'TestTokenContrast|TestHighContrast|TestRouteOtherStandsApart|TestRouteColorsApart'`。改颜色后必跑。
3. **切换外观和主题颜色**：`go test ./internal/view -run 'TestLook|TestAccentLeaves'`，查切换后每个页面、对话框、菜单和托盘面板没有残留的旧颜色。加了按颜色缓存的东西、过渡或新对话框后跑；新对话框加进快照列表，名字以 `dialog-` 开头，就会被查到。
4. **快照**：离屏渲染每个页面，不用启动应用。改动界面后对照前后截图：

   ```bash
   LANFLOW_SNAP_DIR=/tmp/lanflow-snap go test ./internal/view -run 'TestSnapshots|TestTabletSnapshots|TestPhoneSnapshots' -count=1
   ```

   用 `LANFLOW_SNAP_ONLY=proxies` 只渲染名字含 proxies 的快照。
5. **改了界面文字**：跑 `go test ./internal/i18n`。

## 9. 提交前自查

- [ ] 每段文字都过了 §1 第 1 条
- [ ] 没有写死的颜色、字号、圆角、阴影，`TestDesign` 通过
- [ ] 一页最多一个主按钮，危险按钮只在确认框里
- [ ] 图标按钮有名称；状态旁边有文字
- [ ] 浅色、深色、最小窗口、平板、手机的快照都看过，没有截断或重叠
- [ ] 增强对比度、2 倍文字、减少动态效果下仍然可用
