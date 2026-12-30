# 检测页合并为一页，并完成出口 IP 检测的阶段 A–D
状态：已完成（用户 2026-12-23 要求直接完善方案并实现全部能力；同日看过真实运行效果后要求「全面优化、保证可靠、默认全部开启」，据此改了 §1 版式、§10 与 §13 的判定、各项默认值），遗留和没验证的见文末「完成情况」

服务明细与网页出口对比见 [specs/service-evidence/spec.md](../service-evidence/spec.md)。

## 目标
现在「检测」分成泄漏检查、IP 纯净度、解锁检测三栏，要分别点开、分别按按钮，IP 纯净度还要再按一次「在线检测」。部分判断也不可靠：来源没给评分时显示 0 分，没有机房标记就当成住宅。

做完后：
- 三项内容在同一页：最上面一张卡写结论，下面分「出口 IP」「本机泄漏」「服务解锁」等几张卡。每行先写结论，点开看明细。
- 点一次「开始检测」就跑完三组，每次都包含第三方风险评分。
- 出口 IP 还会对照官方网段与 Tor 名单、登记与路由信息、IPv4 / IPv6 双栈和连接耗时；可以测三轮看出口是否变化，可以选择记录历史。
- 每条结论都能看到是哪个来源、对哪个地址说的。来源失败、没给字段、互相矛盾时如实显示，不补成「否」或 0。

举例：用户选中「东京 03」，点「开始检测」。Cloudflare 和 IPQuery 看到 203.0.113.10，IPPure 看到 203.0.113.12。「出口 IP」组列出两个地址，IPPure 的 18 分只写在 .12 下面。若 IPQuery 返回 429，它那行写「限流」，其余结果照常显示。

原方案 120 项检查的去向见 Git 历史：`git show c2610ddc:specs/merge-probe-page/coverage.md`。

## 非目标
- 不做综合纯净度总分，不对不同来源的评分取平均。
- 不做快速 / 标准 / 深度三档模式。只有一种检测，单个来源可在「检测设置」里关闭。
- 不接入有条款或端点问题的服务：Microsoft Copilot、Perplexity、Reddit、Twitch（条款或 robots 限制自动访问），Prime Video（页面 5.8 MB 且条款限制），Grok（没有可靠判据）。
- 不做「商业倾向」：免费来源没有商业用途字段，原方案也说明附件里的字段不能复现。
- 不接入 IPverse、IPsum、FireHOL、DB-IP Lite、ipapi.is：来源、授权或重复性没有核实。
- 不恢复「地区探查」：用户已删除。「同出口节点」只比较已经检测过的节点。
- 不后台定时检测，不后台定时下载名单。
- 不判断账号能否使用：检测不登录，只反映出口。
- 不改概览页出口地图的后台探测，它不得因此访问新的第三方。

## 约束
- 打开页面、切换出口、展开明细都不发请求，只有点按钮（含命令面板、代理页「探测该节点」、启用名单）才发。默认开启的能力也一样：没点过「开始检测」之前不下载名单、不写历史。
- 私网、保留等非公网地址不得发给任何外部查询。
- 日志不写出口 IP 和节点名：诊断包会带走 `lanflow.log`。
- 新包只返回状态码和数据，不返回界面文案：i18n 检查不扫描它们。
- 不需要任何 API Key，全部走 HTTPS，保留证书校验。
- 一轮检测内，「出口 IP」和「服务解锁」的所有请求走同一条路径：节点走隐藏组 `LANFLOW-PROBE`，直连见 §7。路径不可用就报错，不改走别的路径。隐藏组的固定首项是 `REJECT`：内核在所选节点消失时（代理集合更新、节点改名）会退回首项，首项若是 `DIRECT`，剩余请求就会从本机直连发出并记在该节点名下。
- 占用探测组必须持有 `probeExitMu`，该轮请求全部结束后才释放。
- 本机泄漏查的是系统路径，与所选出口无关，界面上要写明。
- 桌面取值按 `DESIGN.md`，手机按 `docs/phone-ui.md`；标题栏固定，下面的内容区滚动。
- 新文案走 `i18n.T` / `i18n.Tf`，英文条目同一提交补齐。
- 只用无窗口测试、快照和本地测试服务器验证。不启动 Lanflow，不改系统代理与 TUN，自动测试不访问公网。
- 本分支已合入 `fix/ui-polish`（到 6cdcdeb），在它的手机布局上改。

## 设计

### 1. 页面
外观以设计时的预览页为准，已从仓库删除，在 Git 历史里：`git show c2610ddc:specs/merge-probe-page/preview.html`（示例数据，可切换浅色 / 深色、桌面 / 手机、已检测 / 未检测）。

```text
检测                                   出口 [东京 03 ▾]  报告 ▾  ⚙  [重新检测]
┌───────────────────────────────┬─────────┬─────────┬─────────┬─────────┐
│ 🇯🇵 45.76.211.38               │ 本机泄漏 │ IP 风险  │ 服务解锁 │ 连接耗时 │
│ 日本 东京 · Vultr AS20473      │ 2 需注意 │ 42 /100 │ 8 /10   │ 148 ms  │
│ [机房] [地区不一致]            │ 2 项正常 │ IPPure  │ 1 部分… │ 首字节…  │
└───────────────────────────────┴─────────┴─────────┴─────────┴─────────┘
┌ 出口 IP  证据 18/18 · 20:37 ↻ ┐ ┌ 本机泄漏  与所选出口无关   ↻ ┐
│ ✓ 地址     45.76.211.38 …   › │ │ ! DNS                 TUN 设置 │
│ ! 网络类型 机房 · Vultr …   › │ │   仅遵守系统代理的应用由…      │
│ …共 9 行                      │ │ …共 4 行，每行两行文字          │
│                               │ └────────────────────────────────┘
│                               │ ┌ 稳定性与历史 ─────────────────┐
│                               │ │ 三轮复测 / 历史                │
└───────────────────────────────┘ └────────────────────────────────┘
┌ 服务解锁  8/10 可用 · 20:37                                     ↻ ┐
│ ✓ ChatGPT │ ✓ Claude │ ✓ Gemini │ ! Netflix │ ✓ YouTube Premium  │
│ …5 列 × 2 行；下面逐条写出不是「可用」的项和原因                    │
└───────────────────────────────────────────────────────────────────┘
┌ 更多服务  只看能否连上 · 8/8 可达                    4 列 × 2 行  ↻ ┐
检测会经所选出口访问 …。[检测设置]
```

- **结论卡**在最上面，不滚动就能看到这次检测的结论。左边是主地址（22 号字，带国旗）、位置与归属、标签；右边四格：本机泄漏（需注意的项数，没有就写「正常」）、IP 风险、服务解锁（可用数 / 总数）、连接耗时。
  - 风险格写各来源里最高的一个分数，下面写明是哪个来源、其他来源各给多少。它不是综合分；没有分数时写「—」和原因。任一来源标记 VPN、代理、Tor 时，小字优先写这个标记。
  - 标签只用于影响使用的事实：网络类型、地区不一致、命中 Tor 或 DROP、VPN / 代理标记、「N 个出口地址」、与直连地址相同。没有就不放，不为凑数放「正常」标签。
  - 未检测：左边写「还没有检测 <出口>」和一句说明，四格写「—」「未检测」。检测中：已得到的先显示，其余转圈。没有取得地址：写原因；有上次地址时写「上次测到 …，本轮未确认」，四格不拿旧数据当本轮结论。
- **两栏**：左「出口 IP」占约六成，右「本机泄漏」和「稳定性与历史」上下排列。两栏高度相差不超过一行时底边对齐，否则各按内容高度，不留大块空白。明细仍是点开看，在卡片内展开。
- **出口 IP 行**高 40，之间有发丝线；行首是状态标记，行末是展开箭头。多个地址时按地址分块的规则不变（见下）。**右栏的行**高 52：第一行名称，第二行结论，写不下时截断、悬停和展开看全文；修复入口（「TUN 设置」等）在行末。
- **服务格**高 52：状态标记、名称、「结论 · 地区」。不是「可用」「可达」的项，在格子下面逐条写「<服务>：<原因>」，不用悬停就能看到原因；带说明的「可用」「可达」项排在后面，用弱化文字，格子里已写全的不重复。耗时放在悬停提示和报告里。
- **状态标记**用形状和颜色一起区分，不再每行一个彩色圆点：正常是细的绿色对勾，需注意是实心橙底叹号，有问题是实心红底叉，未检测 / 未知是空心灰圈，进行中是转圈。需注意的项因此比正常项醒目。做成 `Kit` 组件，桌面和手机共用。
- **初始状态就画出全部内容**：未检测的行写这一行查什么。用户不点按钮也能看到页面包含哪些内容。
- **滚动**：标题栏固定，下面整块滚动。默认窗口 1180 × 780 一屏放不下时允许滚动，不缩小字号和行高（`specs/ui-redesign` 决策 18）；1000 × 680 下没有截断或重叠。
- **主按钮**只有一个，在标题栏：没有任何结果时「开始检测」，有结果时「重新检测」，进行中变为「停止」。每张卡标题行右侧的 ↻ 只重跑这一组，是轻量按钮。「报告」是一个菜单：复制报告、导出报告、导出完整报告。出口名再长也不能把按钮挤出窗口：下拉框有宽度上限，名称省略，悬停看全名。
- **没手动选过出口时**跟随主代理组的当前节点；从本页开始一轮后，页面停在这一轮的出口上，离开检测页再进来才恢复跟随，否则主代理组中途换节点会让刚得到的结果从页面上消失。
- **附加对比域名**的输入框在「DNS 对比」行的明细里，未检测时也能展开填写。`ProbeAll` 和本机泄漏组的 ↻ 都使用它。
- **本机泄漏**：四行，沿用现有明细与修复入口。不显示 `LeakItemIPType`，它与「出口 IP」组重复。IPv6 行的明细增加 NAT64 / DNS64 一项（§7）。标题旁写「与所选出口无关」；会直接访问谁写在页脚和该卡标题的悬停提示里。
- **出口 IP**：只有一个地址时如上图。多个地址时按地址分块；同一地址族有多个地址时，前面先有一行「观察到 N 个出口地址」（需注意）。IPv4 和 IPv6 各一个是正常的双栈，不提示。双栈测试看到的新地址同样单独成块。每块标题写地址、IPv4 / IPv6 和看到它的来源，块内是网络类型、地区、风险、网段名单，以及做过查询的登记与路由；「双栈」「连接耗时」「数据来源」始终各只有一行，在组末尾。
- **没有得到地址时**：地址行写明原因；出口缓存里有上次的地址时，另写「上次测到 <地址>（<时间>），本轮未确认」，只附本地库的归属，不显示评分，也不显示任何「正常」或「一致」的结论。
- **数据来源明细**：每个来源一行，写状态、看到的地址、耗时、近期成功率、暂停或限流到何时；再写本地地理库与 ASN 库的时间，超过 30 天标「较旧」，未安装时写「本地库未安装」并给出前往设置的链接。
- **被用户关闭的能力仍占一行（或一张卡的标题行）**，写「未启用」并给出启用链接。
- **没测成的不算不可用**：失败、已停止、限流、需要验证、无法判断都不计入「可用」，也不写成「不可用」，组标题另写「N 项未确认」；全部没测成时只写「未测到」。
- **状态取色**：风险行按各来源中最高的一档取（沿用现有 35、70 两个分界），文字始终分列各来源的分数。机房、来源矛盾、地区不一致、RPKI 无效、命中云网段、部分可用、需要验证为橙；命中 Tor 或 DROP、泄漏、不可用为红；未知、未检测、限流、无法判断为灰。
- **内核未启动**：本机泄漏卡显示「需要内核运行」，之前的结果改成灰色标记并写明是上次的结论和时间；所选出口是直连时另外几组仍可检测。
- **检测设置**：标题栏的设置图标打开对话框（手机在「⋯」里），见 §9。

手机（`env.PhoneUI && e.Phone`）：标题栏只留返回、标题和「⋯」（复制报告、导出报告、检测设置），下面依次是出口行（点开选择）、整宽主按钮、结论卡（四格排成 2 × 2）、出口 IP、本机泄漏、服务解锁与更多服务（2 列服务格，原因逐条写在格子下面）、稳定性与历史。每行两行文字，可点区域 ≥ `env.TouchSize`，没有只能靠悬停看到的内容。离开检测页（切到别的标签或页面）时收起推入的出口列表，再次进入时看到的是检测页本身；页面为此实现外壳会调用的 `Hidden()`，它可能在应用转入后台时从非界面线程调用，不得与绘制产生数据竞争。

### 2. 数据（`internal/model/probe.go`）
```go
// 出口 IP 的来源名称
const (
    SourceCloudflare = "Cloudflare"
    SourceIpify      = "ipify"
    SourceIPQuery    = "IPQuery"
    SourceIPPure     = "IPPure"
    SourceCloudflare4 = "Cloudflare IPv4" // 双栈测试
    SourceCloudflare6 = "Cloudflare IPv6"
    SourceRegistry   = "RDAP"
    SourceRIPEstat   = "RIPEstat"
    SourcePTR        = "PTR"
)

// 来源状态
const (
    SourcePending  = "pending"
    SourceOK       = "ok"
    SourceTimeout  = "timeout"
    SourceLimited  = "limited"  // HTTP 429
    SourceRefused  = "refused"  // HTTP 401 / 403
    SourceInvalid  = "invalid"  // 空体、HTML、JSON 错误、没有合法公网地址
    SourceFailed   = "failed"   // 其余网络错误与 HTTP 状态
    SourceCanceled = "canceled"
    SourceOff      = "off"      // 用户关闭了这个来源
    SourceSkipped  = "skipped"  // 本轮不适用，如没有地址可查
    SourceMismatch = "mismatch" // 指定查询返回的网段不含所查地址，结果拒收
    SourcePaused   = "paused"   // 限流或连续失败后暂停中，见 §4；界面只写「暂停中」和何时再试，不断言原因
)

// SourceFact 是一个来源在本轮的原始说法。指针为 nil 表示来源没有给出这个字段。
type SourceFact struct {
    Source, Status, Detail string
    IP      string // 来源实际看到的地址，已规范化
    Country string // 来源给的国家（ISO），没有则为 ""
    Colo    string // 仅 Cloudflare
    City, Subdivision, Postal, TimeZone string // 来源给的精细位置，只在该来源名下显示
    Timing  *Timing
    Millis  int       // 本次请求耗时，0 = 没有请求
    RecentOK, RecentTotal int // 本次运行期间对这个来源最近最多 20 次实际请求的成功数与总数
    RetryAt time.Time // 仅 limited / paused：何时会再试
    Score   *int   // 0–100，越高越有风险；各来源量纲不同，不可合并
    Datacenter, Residential, Mobile, VPN, Proxy, Tor, Broadcast *bool
}

// ExitAddress 是本轮观察到的一个地址及对它的结论。
type ExitAddress struct {
    IP      string
    SeenBy  []string     // 看到这个地址的来源
    Local   EndpointInfo // 只含本地库的内容，不得用在线来源回填
    Place   *Place       // 显示用位置
    PlaceFrom string     // Place 的来源：SourceCloudflare 或 "GeoIP"
    Kind    string
    KindFrom []string    // 支持 Kind 的来源；本地推测为 "ASN"
    Region  string       // RegionMatch / RegionDiffer / RegionUnknown
    Hints   []string     // 弱线索代码：HintEducation、HintSatellite、HintStatic、HintDynamic
    Lists   []ListHit    // 命中的名单
    ListsChecked []string // 实际比对过、未过期且覆盖该地址族的名单 ID
    Registry *Registry   // nil = 没有查询
}

// Timing 是一次 HTTPS 请求的分段耗时（毫秒）。
type Timing struct {
    ViaNode bool // 经节点：Setup 含节点建链、目标 TCP 与 TLS，不能拆开
    TCP, TLS int // 仅直连
    Setup, FirstByte, Total int
}

type ListHit struct { List, Prefix string; Tags []string } // Tags：服务、区域、SBL 编号
type Registry struct {
    RDAPStatus, RoutingStatus, RPKIStatus, PTRStatus string // Source* 状态
    RDAPAt, RoutingAt time.Time // 实际查询的时间，来自缓存时早于本轮
    RIR, Name, Handle, Org, Country, Range string
    Registered, Updated time.Time
    Prefix string
    Origins []Origin // 每个起源 ASN 各自验证
    PTR []string
}
type Origin struct { ASN, RPKI string } // RPKI：valid / invalid_asn / invalid_length / unknown / ""（没查到）

type IPReport struct {
    Target    string
    Running   bool
    Error     string        // 只在没有任何来源给出地址时设置
    LastKnown *ExitAddress  // 仅在本轮没有得到地址、而出口缓存里有时设置，只含本地证据
    LastKnownAt time.Time
    GeoAt, ASNAt time.Time  // 本地库的时间，零值 = 未安装
    Addresses []ExitAddress // 第一个是主地址
    Sources   []SourceFact
    SameExit  []string      // 本次运行期间检测过、主地址相同的其他节点
    DirectSame *bool        // 主地址是否与直连地址相同；nil = 在当前网络下没测过直连、直连没有同一地址族的地址，或本身就是直连；换网时清除
    PathNote  string        // locate.Analyze 的路径说明（入口出口对比、名称与实测不符、延迟不合理）
    Valid, Planned int      // 完整度：有效项 / 计划项
    CheckedAt time.Time
}

// ProbeState 新增：
type ProbeRun struct { Target string; Running bool }
// ProbeState.Run ProbeRun
// ProbeState.Stability map[string]StabilityReport // 按出口
// ProbeState.Reach map[string]UnlockReport        // 更多服务，按出口
type StabilityReport struct {
    Target string; Running bool; Error string
    Samples []StabilitySample // 每轮一条；失败也保留
    CheckedAt time.Time
}
type StabilitySample struct { At time.Time; OK bool; IPs []string; Millis int }
```
- `IPKind` 新增 `IPKindISP`（运营商网络）和 `IPKindConflict`（来源不一致）。`locate.Kind` 由名称关键字命中运营商时返回 `IPKindISP`，不再返回 `IPKindResidential`；`IPKindResidential` 只在 IPPure 明确报告 `isResidential: true` 时出现。
- 解锁状态新增 `UnlockReachable`（「可达」：能连上、网站正常应答，但不能证明功能可用；「更多服务」和 Google 搜索使用，计入「可用」的项数）、`UnlockChallenge`（「需要验证」）、`UnlockLimited`（「限流」）、`UnlockUnknown`（「无法判断」）；`UnlockPartial` 改为通用的「部分可用」，由说明写清哪部分不可用。判定规则见 §13。
- 完整度：计划项是本轮已启用且适用的证据项（地址、位置、ASN、网络类型、地区、各风险来源、每份名单、RDAP、路由、RPKI、PTR），超时、失效、缺字段计入计划项但不计入有效项；未启用、不适用的不计入。计划项为 0 时不显示。
- 泄漏状态新增 `LeakUnknown = "unknown"`，显示「未确认」。
- 删除 `RiskInfo`、`Native*`、`IPReport` 的单地址旧字段和 `UIState.ProbeTab`。界面与服务一起发布，不留兼容字段；配置里残留的 `ProbeTab` 会被 JSON 忽略。

### 3. 接口（`internal/app/api.go`）
```go
// ProbeAll 在后台跑完三组，立即返回。同一时间只允许一轮。
// 进度写入 Probe()（TopicProbe）和 LeakCheck()（TopicNet）。
ProbeAll(target, leakDomain string) error
// StopProbe 停止 ProbeAll 的当前一轮；没有在跑时不做任何事。
StopProbe() error
// ProbeStability 每隔 15 秒测一次出口，共三轮；与 ProbeAll 互斥，可用 StopProbe 停止。
ProbeStability(target string) error
// ProbeReach 检测「更多服务」；ProbeAll 在设置启用时也会带上它。
ProbeReach(target string) error
// ProbeLists 是各份名单的状态；UpdateProbeLists 下载已启用的名单（ids 为空表示全部已启用）。
ProbeLists() []model.ProbeList
UpdateProbeLists(ids []string) error
// ProbeHistory 汇总某个出口的历史；ClearProbeHistory 删除全部历史。
ProbeHistory(target string) model.ProbeHistory
ClearProbeHistory() error
```
```go
type ProbeList struct {
    ID, Group string // Group："network"（云与 CDN、Tor）、"relay"（Apple）、"drop"（Spamhaus）
    Enabled, Updating, Expired bool
    Partial bool // 由多个文件组成，有的从未取得；重启后仍能看出来
    IPv4, IPv6 int // 各地址族的网段条数；完整且为 0 才能说「不覆盖」
    Entries int; Size int64
    PublishedAt, UpdatedAt time.Time
    Error, Copyright string // Error 为 Source* 状态码
}
type ProbeHistory struct {
    Enabled bool
    Samples, Valid, DistinctIPv4, DistinctIPv6, IPChanges, ASNChanges, KindChanges int
    Compared int // 真正比较过的次数：同一已知网络、同一地址族里第二次及以后的有效观测
    UnknownNetwork int // 仅直连：网络环境未知、没有参与比较的有效观测
    Networks int // 仅直连：记录涉及几个网络环境；大于 1 时界面要写明，不能只写「地址未变」；两个 Distinct 都不超过 1 且 Networks 不超过 1 才算未变
    First, Last time.Time
    Recent []HistoryPoint // 最近 20 条，新的在前
}
type HistoryPoint struct {
    At time.Time; OK bool
    Addr int // 同一地址同一编号，从 1 开始；不含地址本身
    Family int // 4 或 6，0 = 没有取得地址
    ASN, Country, Kind string
    IPPure, IPQuery *int
}
```
- 以上方法的 RPC 级别都是 `LevelUI`：agent（CLI / MCP）不新增访问权限。`Probe()` 对 agent 可读，所以历史不放进 `ProbeState`。
- 窗口依赖这些新方法，`rpc.ProtocolVersion` 升到 4。
- `ProbeIP(target, online)`、`ProbeUnlock`、`RunLeakCheck`、`RunLeakCheckWith` 签名不变，供 ↻、命令面板和 agent 使用。`online=false` 只访问 Cloudflare，不使用 ipify；`online=true` 与 `ProbeAll` 的出口 IP 部分相同。界面一律传 `true`。
- `ctl diag` 的泄漏结果仍含 `LeakItemIPType`；`LeakUnknown` 要像 `LeakWarn` 一样进入 `Findings`。

### 4. 一轮检测
```text
ProbeAll(东京 03)
 ├─ 本机泄漏（系统路径，与右侧并行；内核未启动则跳过，已在检查则不重复启动）
 └─ 等待 probeExitMu（最多 20 秒）→ 选定节点一次
      ① Cloudflare Trace ──失败──→ 同一路径 ipify
      ② IPQuery、IPPure 并行，各自回显看到的地址
      ③ 归并，发布出口 IP
      ④ 本地名单比对，发布
      ⑤ 并行：10 项解锁（及更多服务）｜双栈｜登记与路由（登记与路由要先有地址）
         一个地址也没有时解锁与更多服务照常检测，各写各的结果；
         地址来源和服务都没有收到任何 HTTP 响应时，才写「经该出口的请求全部失败」
      ⑥ 记入历史（启用时）
    → 关闭空闲连接，释放 probeExitMu
```
- 每个阶段的计时从拿到锁后开始。现在 `probeUnlock` 把等锁的时间算进自己的 30 秒，两项连着跑时会被提前截断。
- 单请求超时：Trace 与 ipify 8 秒，IPQuery、IPPure、RDAP 6 秒，RIPEstat 10 秒（实测 RPKI 要 1.7–7.2 秒），服务每项最多 15 秒（§13）。
- 前三步最多 5 个请求：回显 ≤ 2，风险 2，另有 1 次重试由两个风险来源共用。只有超时和 5xx 可重试；429、401、403、格式错误不重试。
- 暂停来源：同一来源连续 3 次临时失败（超时、5xx、网络错误）后暂停 15 分钟；到时下次检测试一次，仍失败则暂停 1 小时；成功即清零。429 按 `Retry-After` 暂停（没有时 15 分钟，最长 1 小时）。暂停中不发请求，记 `SourcePaused`。适用于 ipify、IPQuery、IPPure、RDAP、RIPEstat，不适用于 Cloudflare（它是主回显）。节点本身不通时不计入：同一轮没有任何来源成功，就不算来源的失败。只存在内存里。
- 登记与路由只查主地址和另一地址族的第一个地址，最多两个地址；每个地址 RDAP 1 次（跳转最多 2 次）、network-info 1 次、RPKI 最多 3 个 ASN。同一轮内这两个来源各自并发 1。双栈、登记、路由、PTR 合计最多 30 秒（与解锁相同），到时未完成的记 `SourceTimeout`，已得到的保留；这种超时不算来源的连续失败。
- 响应体上限 64 KB（RDAP 与引导表 512 KB），超过即为 `SourceInvalid`，不解析截断的内容。重定向只允许到同一主机的 HTTPS 地址；RDAP 只允许到五大登记机构的主机。
- 登记与路由的结果只在内存里缓存：RDAP 7 天、路由与 RPKI 6 小时，最多 64 个地址。明细写明查询时间。其他来源不缓存。
- 每轮有自己的编号，写结果和写出口缓存前都核对。停止、内核停止或重启或异常退出、任何热重载（切订阅、改 TUN 等）、切换模式、网络变化与唤醒、用户断开全部连接、更新代理集合后所测节点已不存在，都会结束本轮，之后到达的结果丢弃。结束只做取消和编号作废，不等待。
- 停止后：已得到的结果保留；未完成的来源记 `SourceCanceled`，未完成的解锁项记 `UnlockError` 加说明「已停止」；本机泄漏保留上一次结果。不是用户停止而是被换网、内核重启或重载作废时，说明写真实原因：「网络已变化，请重新检测」「内核已重启或重新加载，请重新检测」。不自动重跑。

### 5. 来源
| 来源 | 地址 | 读取的字段 |
|---|---|---|
| Cloudflare | 现有 `locate.TraceURL` | `ip`、`loc`、`colo` |
| ipify（备用） | `https://api.ipify.org?format=json` | `ip` |
| IPQuery | `https://api.ipquery.io/?format=json` | `ip`、`location.country_code`、`risk.is_mobile / is_vpn / is_tor / is_proxy / is_datacenter / risk_score` |
| IPPure | `https://my.ippure.com/v1/info` | `ip`、`countryCode`、`fraudScore`、`isResidential`、`isBroadcast` |
| Cloudflare 双栈 | `https://1.1.1.1/cdn-cgi/trace`、`https://[2606:4700:4700::1111]/cdn-cgi/trace` | `ip`；用字面地址，两条路径都能指定地址族，也不增加第三方 |
| RDAP | 按 IANA 引导表（IPv4、IPv6 各一份，本机缓存 7 天）最长匹配选登记机构 | `name`、`handle`、`country`、`startAddress` / `endAddress`、`cidr0_cidrs`、`events`、`roles` 含 `registrant` 的组织名 |
| RIPEstat | `/data/network-info/`、`/data/rpki-validation/`，带 `sourceapp=lanflow` | `data.prefix`、`data.asns`、`data.status` |
| PTR | `https://1.1.1.1/dns-query?name=<反向域名>&type=PTR`（`Accept: application/dns-json`），走本轮同一路径 | 主机名 |

- RDAP 的 3xx 响应也带正文，不能当结果解析。转到五大登记机构以外的主机就停止，写「转到未收录的登记机构」。
- 登记国家可能缺失，缺失就留空，不从地址文字里推断；它是登记信息，不参与地区一致性比较。不读取、不显示联系人。
- RPKI `unknown` 表示没有授权记录，写「无授权记录」，与查询失败分开；`invalid_*` 写「需复核」，不写恶意。多个起源 ASN 逐个列出，不据此判断异常。
- IPv6 没测到只写「本轮未测到」，不写「不支持 IPv6」。
- PTR 里的 static、dynamic、dhcp、pool、ppp 等字样，以及名称里的教育网、卫星网络字样，只作为「弱线索」写在网络类型明细里，不改变结论。

`ip-api.com` 整体移除：免费端点只有明文 HTTP，且限非商业使用。

字段校验：
- 地址用 `netip` 解析，IPv4 映射的 IPv6 先还原。私网、回环、链路本地、保留、测试用途地址视为 `SourceInvalid`。测试用固定响应需要文档网段时，由测试注入判定函数。
- 评分只接受 0–100 的数字。缺失、null、文本、越界都是 nil。只有来源真的返回 0 才显示 0。
- 布尔字段只接受 JSON 的 true / false，其余为 nil。
- 一个字段不合法不影响同一来源的其他字段。

### 6. 归并规则
1. 按规范化地址分组，每个来源只属于它自己看到的那个地址。主地址取 Cloudflare 看到的，其次 ipify、IPQuery、IPPure。
2. **网络类型**只看肯定证据，「否」和缺失都不参与：
   | 肯定证据 | 结果 |
   |---|---|
   | 命中云厂商或 CDN 官方网段，IPQuery `is_datacenter`，或 ASN 命中机房 | 机房 |
   | IPQuery `is_mobile` | 移动网络 |
   | IPPure `isResidential` | 住宅 |
   | ASN 名称命中运营商 | 运营商网络 |
   | 机房与另外三种中任意一种同时出现 | 来源不一致，明细列出各自说法 |
   | 移动 / 住宅 / 运营商同时出现 | 取更具体的：移动 > 住宅 > 运营商 |
   | 都没有 | 未知 |
3. **地区**比较这几份独立证据：本地 GeoIP、Cloudflare `loc`、IPQuery、IPPure 的国家，只取看到同一地址的来源。不足两份为未知，全部相同为一致，否则为不一致并列出各自说法。
4. 回填的位置不算证据。现在 `locate` 会在本地库没有国家时用 Trace 位置填 `Exit.Place`，Trace 没有国家时又用本地库填 `Place`，两种情况都会得出假的「一致」。
5. 「原生 / 广播」不再由两地是否一致推断。IPPure 的 `isBroadcast` 作为它自己的说法写在风险明细里。
6. VPN、代理、Tor 标记写在风险明细，任一来源为 true 时风险行摘要写出「IPQuery 标记为 VPN」并为黄点。命中 Tor 名单时同样写出。
7. 名单未命中只写「不在名单中」，不推断住宅或安全。过期或不覆盖该地址族（如 Tor 名单只有 IPv4）的名单不参与，写明原因。是否覆盖按文件实际内容判断，界面不写死。
8. 服务解锁组标题旁写出判定地区与出口地区不同的服务数，只作提示。

### 7. 其他修正
- 直连目标的风险查询和解锁检测现在用未绑定网卡的 `netx.Direct`，而出口地址是绑定物理网卡测的。TUN 开启时两者可能是不同出口。改为同一个客户端：桌面用 `netx.PhysicalDirect`，找不到物理网卡时报错；安卓整个应用被排除在 VPN 之外，普通直连客户端就是真正的直连；iOS 向系统查询 VPN 状态，只有确认已断开才用普通客户端，其他状态或查询失败都报错「隧道运行时无法检测直连出口」。
- WebRTC 检查在 STUN 没有响应时现在判为「正常」，改为「未确认」：没有响应只说明本次没测到。
- `measureExit` 保存出口前没有分析路径，会抹掉出口地图上已有的路径说明；缓存文件写入失败时会丢弃有效的测量结果；链式代理末端节点可能选不中。照 `probeNodeLocked` 的做法处理。
- NAT64 / DNS64：用系统解析器查 `ipv4only.arpa` 的 AAAA。系统 DNS 由 Lanflow 接管时答案不可信，写「由 Lanflow 接管，未判断」。
- `LeakItemIPType` 明细里「Lanflow 本身不访问这些网站」已不属实，删掉这句。
- `locate.Kind` 按名称判断类型时，英文关键字按单词边界匹配（允许复数），中文别名仍按子串，避免把 `Amazonia`、`Lawson` 认成 AWS；Google Fiber（AS16591）等例外单列。只有通用机房词（hosting、server、cloud）与运营商词同时命中、又不是已知运营商品牌时返回未知。

本机泄漏的结论（`internal/app/leak.go`）：
1. **没有证据就是「未确认」**（`LeakUnknown`），不写「需注意」，更不写「正常」。组标题把未确认的项数写出来。
2. **WebRTC**：先看 STUN 看到的地址是不是本机真实地址（物理网卡取得的公网地址，IPv6 还包括本机全部接口地址及同一 /64），是就不给正常；再看是否等于代理出口。只有 Lanflow 的 TUN 开着才写「经过 Lanflow」；没开而地址等于代理出口时写「UDP 从代理出口出去，但不是 Lanflow 接管的」。地址只与同一地址族比较，没有同族地址就写未确认。
3. **DNS**：Lanflow 的 TUN 没开时看到的 Fake-IP 不是 Lanflow 分配的，不能算通过。TUN 用真实 IP 模式时，「系统与内核结果相同」不能证明查询经过 Lanflow，写未确认并说明。
4. **DNS 对比**：系统结果是 Lanflow 的 Fake-IP 时写「由 Lanflow 解析，无需对比」；是别人的 Fake-IP 时写未确认并指向 DNS 行。至少有两路独立结果且一致才写「一致」。TUN 劫持 53 端口时，公共 DNS 的查询绑定物理网卡发出；做不到就不算独立的一路。
5. **IPv6**：只有路由表确认没有 IPv6 默认路由，或系统明确报网络不可达时，才写「没有 IPv6」；收到任何 HTTP 响应都说明能连通。超时、证书错误、路由读不到写未确认。TUN 开着时结合路由判断：走 TUN 且不是本机地址为正常；走 TUN 但是本机地址写「已进入 Lanflow，但按规则直连」（需注意）；不走 TUN 且连得通为未通过，不走 TUN 但本次没连通为需注意。走 TUN 而没连通为正常，写明本次没有连通。
6. **另一个 TUN**：默认路由属于别的 TUN 网卡时，组顶部写「另一个 TUN（<网卡名>）正在接管本机流量」，建议「先关闭那个软件的 TUN 再检测」，其余依赖路径的结论写未确认。只能给出网卡名，不说是哪个软件。
7. **旧数据不当本次结果**：代理出口本次没取到时可以列出「上次测得」，但不据此下结论，唯一例外是 STUN 地址等于旧出口且已知本机公网地址与之不同。换网时立即清掉本机公网地址。收到非 200 响应时写「返回 HTTP N，没有取得地址」，不归因于节点。
8. **结果过期**：记下检测时的 TUN、系统代理、模式和网络，任一变化后结果标「网络或设置已变化，请重新检测」，不再参与结论卡。单独点的泄漏检查同样会被换网、内核重载作废。
9. **手机**：以「VPN 是否已连接」代替 TUN 开关。安卓把 Lanflow 自己排除在 VPN 之外，测到的不代表其他应用，四项写未确认并说明原因。iOS 判断不了的写未确认。手机文字不提「开启 TUN / 系统代理」。

### 8. 名单
| ID | 地址 | 刷新 / 过期 | 最少条数 | 默认 |
|---|---|---|---|---|
| `tor` | `https://check.torproject.org/torbulkexitlist` | 6 小时 / 24 小时 | 300 | 开 |
| `aws` | `https://ip-ranges.amazonaws.com/ip-ranges.json` | 1 天 / 7 天 | 8000 | 开 |
| `google` | `https://www.gstatic.com/ipranges/cloud.json` | 1 天 / 7 天 | 500 | 开 |
| `oracle` | `https://docs.oracle.com/en-us/iaas/tools/public_ip_ranges.json` | 1 天 / 7 天 | 500 | 开 |
| `cloudflare` | `https://www.cloudflare.com/ips-v4`、`ips-v6` | 1 天 / 7 天 | 8 与 3 | 开 |
| `apple` | `https://mask-api.icloud.com/egress-ip-ranges.csv`（12 MB） | 3 天 / 14 天 | 100000 | 开，可单独关闭 |
| `drop` | `https://www.spamhaus.org/drop/drop_v4.json`、`drop_v6.json`、`asndrop.json` | 1 天 / 48 小时 | 500、20、100 | 开，可单独关闭 |

- 前五份作为一组「官方网段与 Tor」一起开关（约 3.3 MB）。默认全部开启：首次点「开始检测」时下载从未取得的名单，共约 15 MB；从设置里重新启用时立即下载。之后只在点「开始检测」或「立即更新」时刷新到期的名单，刷新不阻塞检测，下载完用新名单重新比对本机已有的结果。首轮名单还没到时，「网段名单」行写「正在下载，完成后自动比对」，不写「未命中」。`ProbeIP(…, true)` 也会下载从未取得的名单。
- 下载失败的名单按 10 分钟、1 小时、6 小时退避，不在每次检测时重试；「立即更新」不受限。429 按 `Retry-After`，不换路径重试；403 可换一条路径试一次。连续 20 秒收不到数据就放弃该文件。小名单最多 3 份并行，Apple 的大文件排最后。未过期的旧名单继续使用。
- 首次下载前，页脚写明「首次检测会下载约 15 MB 名单」。
- 下载线路：内核运行时先经代理，再直连。不用镜像：没有可核对的校验值。不占用探测组，不计入检测的请求数。
- 替换前检查：TLS、大小上限（解压后 Apple 32 MB、AWS 8 MB、其余 1 MB）、格式、地址族、条数下限；出现非公网段、过宽前缀（IPv4 短于 /8、IPv6 短于 /16）、条数比旧版少一半以上、发布时间倒退时拒绝；旧版已过期时不再拿它比较条数和发布时间，否则发布方正常的大改动会让名单一直更新不了。DROP 末行必须是 metadata 且条数相符。AWS 另核对响应头里的 MD5。
- 拒绝或失败时保留旧版并记下原因；文件和 ETag / Last-Modified 在检查通过后才一起替换；另存上一版，当前文件读不出来时退回上一版。
- 文件放 `CacheDir/ipintel/`，平铺、权限 0600，存为紧凑格式；列入「清理缓存」。它们可重新下载，放缓存目录就不会进系统备份。
- 查询结构常驻内存：除 Apple 外合计不超过 2 MB，Apple 不超过 16 MB；空闲时与地理库一起释放。iOS 只在主应用里使用。
- 名单不随安装包分发。`THIRD-PARTY-NOTICES.md` 列出来源；DROP 命中和设置里写「数据：The Spamhaus Project · 日期 · 版权原文」。
- 命中 Apple 只写「属于已公布的 iCloud 专用代理网段」，命中 Cloudflare 只写「属于 Cloudflare 公布的网段」，都不推断用户设备的设置或 WARP。

### 9. 检测设置
```go
// Settings.Probe，只在本机生效：不进入配置同步、备份和导出，agent 不能修改。
type ProbeSettings struct {
    IPQuery, IPPure, Registry, DualStack bool // 默认 true
    NetworkLists, AppleRelay, SpamhausDROP bool // 默认 true
    MoreServices bool // 默认 true
    History      bool // 默认 true
}
```
手机上是推入的一页（按 `docs/phone-ui.md` 对长内容的规定）。对话框分四组：在线来源、本地名单（条数、大小、更新时间、错误、「立即更新」）、更多服务、历史（「清除历史」要先确认）。每个开关下写清会访问谁、会让对方看到什么。关闭来源后下一轮生效。

### 10. 更多服务
只判断能否连上，单独计数，不混进「8 / 10 可用」。`ProbeAll` 默认带上它：
| 服务 | 请求 | 可达的判据 |
|---|---|---|
| GitHub | `HEAD https://github.com/robots.txt` | 200 |
| GitHub Copilot | `GET https://api.githubcopilot.com/_ping` | 200，正文 `OK` |
| Docker Hub | `GET https://registry-1.docker.io/v2/` | 401，且 `WWW-Authenticate` 指向 `auth.docker.io` |
| npm | `GET https://registry.npmjs.org/-/ping` | 200，JSON 对象 |
| PyPI | `GET https://pypi.org/simple/six/`（JSON 格式） | 200，`name` 为 `six` |
| Google AI Studio | `GET https://aistudio.google.com/` | 200 或 302 到本站；`Location` 含 `available-regions` 时写「疑似地区受限」 |
| Google 接口 | `GET https://play.googleapis.com/generate_204` | 204，空正文 |
| Apple 联网检查 | `GET https://captive.apple.com/hotspot-detect.html` | 200，含 `Success` |

都不跟随跳转，用 Lanflow 自己的 User-Agent，不带凭据，不重试。没命中判据时按 §13 的通用规则。403 不推断为地区限制。不填判定地区。

### 11. 稳定性与历史
- 三轮复测：每轮新建连接，请求 Trace（失败时 ipify）。轮与轮之间释放探测组，每轮重新选定节点。结果写有效轮数、不同地址数、变化次数和耗时范围；失败的轮不算换过地址。地址只与同一地址族的上一次比较：ipify 只返回 IPv4，双栈出口一次回显 IPv6、一次回显 IPv4 不是出口变了，历史同理。只写观察到的事实，例如「3 轮有效，地址未变」，不写「固定 IP」。
- 历史默认开启。启用时，`ProbeAll`、`ProbeIP(…, true)` 和每轮复测各记一条；没有真正发出过请求的（探测端口不可用、等不到探测组、切换节点失败、来源都在暂停）不记。历史文件和它用到的安装密钥只在第一次写入时创建，读取和清理不创建。
- 存 `DataDir/probe-history.json`（安卓 `<应用目录>/no_backup/<应用名>/`，iOS `DataDir/no-backup/`，不备份标记打在目录上），0600，原子写。每条只有：时间、是否成功、出口名与地址的摘要、地址族、网络环境摘要（只用于直连，由网卡与网关算出）、ASN、国家、网络类型及判定它的来源、两个评分。不存地址原文、节点名、主机名或第三方响应。
- 摘要是 HMAC-SHA256，密钥由安装密钥经 HKDF 派生，用独立的用途标识。
- 保留 30 天，最多 5000 条。关闭后不再追加，已有记录保留到清除或到期。清除后，清除前开始的检测不得再写入。
- 直连的变化只在同一网络环境内比较。网络类型只在判定来源相同的记录之间比较：某个来源超时或被关闭时类型会退到较弱的证据，那不是出口变了。判定来源包括所有参与判断的证据：风险来源、实际比对过的云厂商与 CDN 名单（未命中也算）、本地 ASN 库是否认得这个地址；只存来源的固定标识。历史行写「22 天内 36 次有效观测，地址未变」这样的事实；没有任何两次可比较时（每个网络只测过一次、网络环境未知）写灰点和原因，不写「没有变化」。
- 不进入同步、备份、数据包、诊断包和反馈，也不进入手机的系统备份：安卓放到系统规定的 `no_backup` 目录；iOS 标记为不备份，做不到时写进 `docs/limitations.md`。

### 12. 入口与报告
- 命令面板「运行泄漏检查」：打开检测页，只跑本机泄漏组。
- 代理页「探测该节点」（参数 `ip:<节点>`）：打开检测页、选中节点并调用 `ProbeAll`。参数 `unlock…` 没有调用方，删除。
- 「在浏览器中检查 IP 纯净度」保留，放进风险行的明细。
- 复制 / 导出报告变为一份，标题「检测报告 · <出口>」，依次是各组中已有结果的部分，文件名 `lanflow-probe-report-<时间>.md`。未检测的组写「未检测」，来源状态和分地址结果都要写出。
- 报告默认打码：公网 IPv4 只留前两段（`203.0.x.x`），IPv6 只留前 32 位，PTR 主机名只留注册域，网段按同样规则处理；节点名写成「节点」，不写订阅名、经纬度和请求地址。标题栏「复制报告」「导出报告」都用打码版。需要完整内容时，导出对话框（桌面）或「⋯」菜单（手机）里另有「导出完整报告」，要先确认，确认文字写明含完整地址与节点名。打码在一处实现并覆盖全部文字，不逐行处理。

### 13. 服务判定
检测只反映所选出口、不登录，页脚写「结果只反映当前出口，不代表账号一定可用」。

通用规则（「服务解锁」和「更多服务」共用）：
1. 「可用」「可达」「部分可用」「不可用」都必须命中该服务自己的明确标记。什么都没命中就是「无法判断」，不拿 200 当可用，也不拿非 200 当不可用。
2. 服务自己的正反面证据优先；没有时再看公共情况：连接失败、超时 → 失败；人机验证（`cf-mitigated: challenge`、Google 的 `/sorry/` 等）→ 需要验证；429 → 限流；451 → 不可用「因法律原因不可用」；403 → 无法判断「拒绝访问，原因不明」；5xx → 无法判断「服务器错误（HTTP N）」；其余 → 无法判断「页面内容不符，可能已改版」。
3. 依赖「没有某标记」的结论，在正文截断或中断时一律写无法判断或失败。
4. 每个请求有自己的读取上限和停止条件：读到所需标记就关闭连接，不下载整页。同一服务的请求并行，每项服务最多 15 秒。5xx 可重试一次，403、429 不重试（Claude 接口的 403 除外，见下）。
5. 请求不带凭据，不沿用上一次检测的 Cookie。跳转次数过多写无法判断「反复跳转」。trace 失败或 `loc` 为空、`XX`、`T1` 算地区未知，不能当成「不在未支持集合里」。跳转目标解析成 URL 后比较主机和路径，不对整串做包含判断。
6. 地区取该服务自己判定的地区，取不到就留空，不猜、不默认 US。
7. 固定影片 ID、地区名单等会过期的数据集中放在一处，写明来源和核对日期。

各服务（标记与位置为 2026-12-23 从美国出口实测；不支持地区的表现来自公开资料，说明文字用「可能」）：

| 服务 | 请求 | 可用 | 部分可用 | 不可用 | 其余要点与地区 |
|---|---|---|---|---|---|
| ChatGPT | `api.openai.com/v1/models`（无密钥，看地区）、`chatgpt.com/`（前 64 KB）、`chatgpt.com/cdn-cgi/trace`、`ios.chat.openai.com/`（只作补充） | 接口 401 且是 OpenAI 的 JSON 错误，网页 200 且标题为 ChatGPT | 接口通过而网页 403；接口通过而 trace 的地区在 OpenAI 未支持集合里；接口不支持，但网页正常且 trace 的地区已知、不在未支持集合里 | 接口 403 且 `error.code` 含 `unsupported_country` | 网页要求验证 → 需要验证。iOS 域名只用来补说明「手机 App 可能拒绝这个 IP」（正文含 `disallowed ISP` 时），不改变状态。地区取 trace |
| Claude | `api.anthropic.com/v1/models`（无密钥，看地区）、`claude.ai/`（不跟随跳转，前 16 KB）、`claude.ai/cdn-cgi/trace` | 接口 401 `authentication_error`，trace 的地区不在 Anthropic 未支持集合里，且网页 200 或转到登录页；或 trace 的地区已知而网页只要求人机验证（说明「网页对检测程序要求人机验证，未确认能否打开」） | 接口通过而网页是不带验证标记的 403、网页提示地区不支持，或 trace 的地区在未支持集合里 | 接口没有通过，且网页跳到 `app-unavailable-in-region`；或接口两次（隔约 1 秒）都是 403 `forbidden` | 只凭 `claude.ai` 的 403 不下结论。网页要求验证，而 trace 没取到地区或接口连不上 → 需要验证。网页跳到自己的 `/login` 算能打开。地区取 trace |
| Gemini | `gemini.google.com/`（读到地区标记为止，上限 2 MB） | 正文是 Gemini 页面，地区标记 `,2,1,200,"XXX"` 在官方支持名单内，且 `45631641` 不为 false | — | 最终路径 `/unsupported`；或地区标记是官方明确不支持的 | 标记在约 834 KB 处。带 `SOCS=CAI`。地区不在任一名单、没有地区标记、地区受支持而 `45631641` 为 false → 无法判断。三位代码直接用自带的表比较和换算，不经 `geo.Alpha2`（它不认识 AFG、PRK 等）。官方名单静态保存，不用 Gemini API 的名单 |
| Netflix | 两部授权片 `title/81280792`、`title/70143836` 和自制剧 `title/80057281`（各读到标记为止，上限 1.5 MB） | 任一授权片可看：「可看授权片，不只是自制剧」；只有一部时写明 | 两部授权片都明确不可看而自制剧可看：「只能看到自制剧」 | 三部都明确不可看；或没有影片可看且地区是官方未开通的 CN、KP、RU、SY | 可看 = `metaData` 的 `isAvailable:true`；不可看 = `isAvailable:false` 或 `data-uia="locally-unavailable"`；`og:video` 不作证据。地区取 `requestCountry.id` |
| YouTube Premium | `www.youtube.com/premium?hl=en`（`Cookie: SOCS=CAI`，上限 2 MB） | 出现购买组件 `"premiumPurchaseButtonRenderer":{` 或 `"lpOfferCardViewModel":{` | — | 正文含 `Premium is not available in your country`；跳到 `www.google.cn`；或正文读完整、没有购买组件且地区为 CN | 停在同意页、两种标记同时出现 → 无法判断。地区取 `INNERTUBE_CONTEXT_GL` |
| Disney+ | `www.disneyplus.com/`（前 64 KB） | 200，地区在页面 `countriesConfig` 中有 `marketing`（说明「是否拦截这个 IP 测不出来」） | — | 最终路径为 `/welcome/unavailable`，或标题含 `not available in your region` | 地区没有 `marketing` → 无法判断（也门、利比亚等已开通也没有该字段）。跳到别的网站（如 Hotstar）→ 无法判断并写主机。地区取响应头 `physical-location`，不用网址、标题或响应头 `region` |
| TikTok | `www.tiktok.com/explore`（读到标记为止） | 200 且 `webapp.app-context` 里有两位 `region` | — | 最终路径 `/hk/notfound`、正文含 `hknotfound-page`，或地区为 HK | 「Please wait...」页 → 需要验证。转到 `/about`、`/status`、landing 说明页，或地区为 IN（封禁可能仍有效）→ 无法判断。地区只取 `webapp.app-context` |
| Spotify | `spclient.wg.spotify.com/signup/public/v1/account?validate=1`（只读注册配置，不提交资料） | `is_country_launched:true` 且 `status:1` | — | `is_country_launched:false`（字段必须存在） | `status` 不是 1 → 无法判断并写出数值，320 / 120 补一句「可能限制代理注册」。地区取 `country` |
| Google 搜索 | `www.google.com/search?q=lanflow`（不跟随跳转，不重试） | 200 且正文含 `id="rso"`（有搜索结果） | — | — | 平常返回的是要浏览器运行脚本的外壳页（标题 Google Search、含 `enablejs`）→ **可达**「搜索页能打开，没有当场要求验证」；跳到 `consent.google.*` 或其他国家的 `google.*/search` 也是可达。`/sorry/` 或 429 的异常流量页 → 需要验证；不在 200 的正文里搜 captcha 字样。跳到 `google.cn` → 无法判断。地区只在同意页地址有 `gl` 时取 |
| Bing | `www.bing.com/`（读到标记为止） | 200 且能取到 `window._G`：「国际版」；标题含 Microsoft Bing 但没有地区时只写「首页能打开」 | 最终主机 `cn.bing.com`，或 `RevIpCC`、`Region` 任一为 CN：「国内版」 | — | 地区取 `RevIpCC`，其次 `Region`。跟随跳转时用本次检测专用的临时 Cookie |

「更多服务」8 项的可达判据见 §10，实测仍成立，补充：Docker Hub 的 403 正文同时提到 Docker 与 export control 时写不可用；npm 要求 JSON 类型且正文为空对象；AI Studio 接受同主机的各种 3xx，跳到 `accounts.google.com`、`consent.google.*` 也算可达，`available-regions` 必须先于同主机判断，说明写「未登录，不能确认地区是否支持」；Apple 要求标题和正文都是 `Success`。其余情况按上面的通用规则，不写「不可用」。

一轮服务解锁的下载量约 1 MB（压缩后），比原来多，因为结论所在的位置就在页面后段。

## 已拍板决策
| # | 决策 | 理由 |
|---|---|---|
| 1 | 最上面一张结论卡，下面两栏卡片加服务格，明细点开看（用户 2026-12-23 看过单列列表的真实效果后说「太丑了」；「结论在上，明细展开」仍按先前的选择；具体版式默认，可改） | 单列长表里正常项和问题项一样重，右侧大片空白，结论要逐行找；与概览、统计页的卡片做法一致 |
| 2 | 合并与阶段 A–D 一起做（用户 2026-12-23 要求「实现全部能力」） | 先前选的是阶段 A，用户随后扩大为全部；每张卡单独提交，可按卡回退 |
| 3 | 每次检测都访问第三方来源，默认全开；单个来源可在检测设置里关闭（用户 2026-12-23 选定默认，关闭项来自方案第 08 节） | 一次得到全部结果，同时满足方案的隐私要求；页面写明会访问谁：经出口的来源写在页脚（含备用的 ipify）；本机泄漏不走所选出口，由本机直接访问 Cloudflare、Google 的 STUN 和公共 DNS，写在该组标题旁 |
| 4 | 全部内容在同一页，未检测时也列出所有行（用户 2026-12-23 要求；初始画出所有行是据此的推断，可改） | 不点开、不切换就能看到页面有哪些内容 |
| 5 | 不给综合分，分数按来源分列 | 各来源的含义和量纲不同，平均值没有意义 |
| 6 | 由服务端的 `ProbeAll` 编排，界面不连发三个调用（默认，可改） | 停止、换网和探测组占用要在同一处处理，否则会串线 |
| 7 | 提供「停止」（默认，可改） | 节点不通时一轮可能要几十秒 |
| 8 | ipify 只在用户发起的检测里作备用（默认，可改） | 后台出口探测不应悄悄增加第三方 |
| 9 | 归并逻辑放在新包 `internal/ipquality`，只有纯函数与来源解析，不创建网络客户端（默认，可改） | 能单独测各种异常响应；走哪条路径只由 `internal/app` 决定 |
| 10 | 新接口不对 agent 开放（默认，可改） | 方案要求首版不自动新增 CLI / MCP 权限；agent 仍可用原有三个调用 |
| 11 | 名称命中运营商只写「运营商网络」（默认，可改） | 名称证明不了是住宅线路 |
| 12 | 在线来源、全部名单、更多服务、历史默认都开启（用户 2026-12-23 要求「默认全部开启」）；关闭后仍占一行并可就地启用。三轮复测是单独的动作，不算开关，仍由用户点 | 用户的决定。代价写进检测设置：首次检测约多下载 15 MB，检测时多访问 8 个站点 |
| 13 | Spamhaus 与 Apple 各自有单独的开关（默认，可改） | DROP 本意是拦截流量，用来标注出口属于延伸用途；Apple 文件大 |
| 14 | 名单放缓存目录，历史放数据目录（默认，可改） | 名单可重新下载，历史不能被系统随意清掉 |
| 15 | 登记与路由查询走所选出口，不走本机直连（默认，可改） | 否则登记机构会同时看到本机 IP 和所查出口，把两者关联起来。PTR 同理：经内核 DNS 查询会从本机直连发给 DNS 服务商，所以改用已在访问的 Cloudflare，经同一出口查 |
| 16 | 双栈用 Cloudflare 的字面地址（默认，可改） | 不增加第三方；实测 IPv4 端证书有效，ipify 的 IPv6 端点两次失败 |
| 17 | 默认窗口保证结论卡、两栏和服务解锁不滚动，更多服务可在下方（默认，可改）。**已由 `specs/ui-redesign` 决策 18 放宽：一屏放不下时整页滚动，不缩小字号和行高** | 缩小字号会违反 DESIGN.md |
| 18 | 报告默认打码，完整版单独确认（默认，可改） | 原方案第 08 节要求；报告常被贴到公开的地方 |
| 19 | 不做离线、快速、标准、深度四种模式；断网时显示上次已知地址和本地证据（默认，可改） | 用户选了「每次都发」；上次已知地址覆盖了离线查看的用途 |
| 20 | 来源评分不缓存，登记与路由在内存中缓存（默认，可改） | 原方案允许缓存评分，但用户要求每次都发，缓存会让结果看起来像本轮测得 |
| 21 | 代理集合（proxy-provider）里的节点与普通节点一样可以检测；所选出口找不到时写明「找不到」，不悄悄换成直连 | 内核的 `/proxies` 不列代理集合的节点，只看它会把当前节点当成不存在并改测本机直连，既得到错误的结论，又把本机公网 IP 交给第三方 |
| 22 | 「可用」和「不可用」都要有正面证据，否则写「无法判断」（用户 2026-12-23 要求「保证可靠」） | 旧规则把 Claude 的人机验证说成地区不支持，把 Netflix 仅自制剧说成完整解锁；说不准时写不准，比说错好 |
| 23 | Claude 的接口放行、网页出口地区受支持、网页要求人机验证时写「可用」，并说明未确认网页能否打开（默认，可改） | 人机验证针对的是检测程序而不是出口，美国住宅出口也一样；写「需要验证」会让每个节点都一样，失去区分作用 |
| 24 | 泄漏检查只对有直接证据的情况写「正常」；手机上测不到其他应用时写未确认（用户 2026-12-23 要求「保证可靠」） | 旧写法在别的代理软件接管流量、直连规则命中测试域名时会说「经过 Lanflow」，属于把泄漏说成安全 |
| 25 | 没有出口地址时仍检测各项服务（默认，可改） | 几个地址来源大多在 Cloudflare 上，会一起失败，而 Google、Netflix 可能照常可用 |
| 26 | 试用过本分支旧版的机器不迁移开关（默认，可改） | 正式版没有发布过这些设置；迁移会分不清「旧默认」和「用户关掉的」 |

## 开放问题
无。条款中没有直接答案的点（ARIN 与 RIPE 数据用于第三方商业分发、AWS 与 Oracle 站点条款是否涵盖网段文件）记入 `docs/limitations.md`，相关来源都可单独关闭。

## 验收标准
- [ ] 运行 `go test ./internal/ipquality ./internal/ipregistry ./internal/iplist ./internal/probehist ./internal/netx ./internal/syncfile ./internal/locate ./internal/app/... ./internal/rpc/... ./internal/ctl ./internal/mcp ./internal/i18n ./internal/view/...`，期望全部通过
- [ ] 运行 `go test -race -run 'Probe|Leak' ./internal/app` 和 `go test -race ./internal/iplist ./internal/probehist`，期望通过
- [ ] `TestParseSources`：评分为 0、null、缺失、-1、101、"18" 时，只有 0 得到 0，其余为 nil；空体、HTML、私网地址得到 `SourceInvalid`
- [ ] `TestMergeKind`：IPQuery 全部为 false 且本地无归属时为未知；机房与住宅同时为真时为来源不一致
- [ ] `TestMergeRegionBackfill`：Trace 没有 `loc`、只有本地库有国家时，地区为未知
- [ ] `TestMergeAddresses`：四个来源依次看到 A、A、B 和一个 IPv6 地址时得到三组，B 的评分不出现在 A
- [ ] `TestProbeAllFallback`：Trace 超时、ipify 正常时得到地址，`Colo` 为空；请求全部经过同一客户端
- [ ] `TestProbeAllBudget`：两个风险来源都返回 503 时，出口 IP 部分的请求总数不超过 5；返回 429 时不重试
- [ ] `TestProbeAllDirectBound`：直连目标的回显、风险、解锁都用绑定网卡的客户端；取不到物理网卡时报错且没有请求发出
- [ ] `TestProbeAllStop`：停止后锁被释放，迟到的响应不改变结果，随后可以立即开始新一轮
- [ ] `TestProbePageAllRows`：新打开的页面不点任何按钮就能看到结论卡、全部组标题、9 + 4 + 2 行和 10 + 8 个服务格，且没有调用任何检测接口
- [ ] `TestProbePageOneRun`：点一次「开始检测」后三组都有结果，`ProbeAll` 只被调用一次
- [ ] `TestProbePageFits`：1180 × 780 下「出口 IP」与右栏并排，两栏底边对齐或按各自高度；1000 × 680 下页头不动，内容区能滚动到页脚，没有横向溢出
- [ ] `TestUnlockJudges*`：每项服务都有可用、不可用（有判据的）、需要验证、限流、403、503、内容不符、正文截断的用例；标记放在 256 KB 之后仍能读到；没有任何一项把后五种写成可用或不可用
- [ ] `TestProbeDefaultsOn`：新安装和没有 `probe` 设置的旧配置得到全部开启；用户关掉的项重启后仍是关
- [ ] `TestPhoneTouchTargets` 覆盖检测页，两种外观、中英文下没有小于 44 的可点元素
- [ ] 运行 `git grep -n 'ip-api\.com' -- internal docs`，期望没有输出
- [ ] 运行 `LANFLOW_SNAP_DIR=<目录> LANFLOW_SNAP_ONLY=probe go test -run 'Snapshots$' ./internal/view`，查看未检测、检测中、单地址、两个地址、来源失败五种状态，没有截断或重叠
- [ ] `TestRDAP*`：带正文的 3xx 不被当作结果；跳到未收录主机时停止；缺国家、缺组织时留空；最长匹配正确
- [ ] `TestRPKIStatus`：四种取值、`error` 外层状态和超时各自区分
- [ ] `TestListUpdate*`：截断、HTML、空体、条数骤减、错误地址族、时间倒退时旧版仍可查询；坏响应的 ETag 不被保存；当前文件损坏时退回上一版
- [ ] `TestListLookup`：嵌套前缀与重复前缀返回全部标签；过期名单不出现在 `ListsChecked`
- [ ] `TestReachJudges`：每个服务的可达、403、429、451、验证页结果符合设计
- [ ] `TestProbeStability`：三轮中一轮失败时变化次数不增加；两轮之间 `probeExitMu` 可被别人取得；停止后立即结束
- [ ] `TestProbeHistory*`：文件里搜不到地址原文与节点名；关闭后不追加；清除后迟到的结果不写入；30 天外的记录被删除
- [ ] `TestProbeSettingsLocalOnly`：导出的同步文件和备份不含 `probe` 设置；agent 不能修改
- [ ] `TestReportRedaction`：默认报告里搜不到完整的 IPv4、IPv6、PTR 主机名和节点名；完整报告在确认前不会生成
- [ ] `TestSourcePause`：连续 3 次 5xx 后下一轮不访问该来源；到时恢复；429 按 `Retry-After`；全部来源都失败的一轮不计入
- [ ] `TestProbeLastKnown`：全部来源失败时显示上次地址和时间，没有评分，也没有「一致」
- [ ] `TestRDAPMismatch`：返回的网段不含所查地址时记 `SourceMismatch`，字段不采用
- [ ] `TestProbeSourceOff`：关闭某来源后本轮没有访问它的主机
- [ ] `TestProbeProviderNode*`：节点只存在于代理集合时可以检测、出口列表里有它、主组当前是它时默认出口就是它；更新集合后它消失则本轮结束，仍在则不受影响
- [ ] 手工（需用户在真实环境进行）：选一个节点检测一次，四个来源的真实返回能被解析；TUN 开启时直连目标显示的是本机公网地址

## 完成情况
2026-12-29 对照代码、测试和提交记录核对，代码已落地。任务卡等过程文件已删除，需要时查 Git 历史：`git show c2610ddc:specs/merge-probe-page/`。

- 没有记录：用真实内核验证一次；人工看过五种状态的快照。
