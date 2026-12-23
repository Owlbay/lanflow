# 检测页合并为一页，并完成出口 IP 检测的阶段 A–D
状态：已定稿（用户 2026-12-23 要求直接完善方案并实现全部能力）

## 目标
现在「检测」分成泄漏检查、IP 纯净度、解锁检测三栏，要分别点开、分别按按钮，IP 纯净度还要再按一次「在线检测」。部分判断也不可靠：来源没给评分时显示 0 分，没有机房标记就当成住宅。

做完后：
- 三项内容在同一页、同一个列表里，分成「本机泄漏」「出口 IP」「服务解锁」三组。每行先写结论，点开看明细。
- 点一次「开始检测」就跑完三组，每次都包含第三方风险评分。
- 出口 IP 还会对照官方网段与 Tor 名单、登记与路由信息、IPv4 / IPv6 双栈和连接耗时；可以测三轮看出口是否变化，可以选择记录历史。
- 每条结论都能看到是哪个来源、对哪个地址说的。来源失败、没给字段、互相矛盾时如实显示，不补成「否」或 0。

举例：用户选中「东京 03」，点「开始检测」。Cloudflare 和 IPQuery 看到 203.0.113.10，IPPure 看到 203.0.113.12。「出口 IP」组列出两个地址，IPPure 的 18 分只写在 .12 下面。若 IPQuery 返回 429，它那行写「限流」，其余结果照常显示。

外观见同目录 `preview.html`（示例数据，只画了三组合并和阶段 A 的行，其余以本文为准）。原方案 120 项检查的去向见 `coverage.md`。

## 非目标
- 不做综合纯净度总分，不对不同来源的评分取平均。
- 不做快速 / 标准 / 深度三档模式。只有一种检测，单个来源可在「检测设置」里关闭。
- 不接入有条款或端点问题的服务：Microsoft Copilot、Perplexity、Reddit、Twitch（条款或 robots 限制自动访问），Prime Video（页面 5.8 MB 且条款限制），Grok（没有可靠判据）。
- 不接入 IPverse、IPsum、FireHOL、DB-IP Lite、ipapi.is：来源、授权或重复性没有核实。
- 不恢复「地区探查」：用户已删除。「同出口节点」只比较已经检测过的节点。
- 不后台定时检测，不后台定时下载名单。
- 不改原有 10 项解锁服务的判定规则。
- 不改概览页出口地图的后台探测，它不得因此访问新的第三方。

## 约束
- 打开页面、切换出口、展开明细都不发请求，只有点按钮（含命令面板、代理页「探测该节点」、启用名单）才发。
- 私网、保留等非公网地址不得发给任何外部查询。
- 日志不写出口 IP 和节点名：诊断包会带走 `lanflow.log`。
- 新包只返回状态码和数据，不返回界面文案：i18n 检查不扫描它们。
- 不需要任何 API Key，全部走 HTTPS，保留证书校验。
- 一轮检测内，「出口 IP」和「服务解锁」的所有请求走同一条路径：节点走隐藏组 `LANFLOW-PROBE`，直连见 §7。路径不可用就报错，不改走别的路径。隐藏组的固定首项是 `REJECT`：内核在所选节点消失时（代理集合更新、节点改名）会退回首项，首项若是 `DIRECT`，剩余请求就会从本机直连发出并记在该节点名下。
- 占用探测组必须持有 `probeExitMu`，该轮请求全部结束后才释放。
- 本机泄漏查的是系统路径，与所选出口无关，界面上要写明。
- 桌面取值按 `DESIGN.md`，手机按 `docs/phone-ui.md`；页面本身不滚动，只有列表滚动（`docs/design.md` §4）。
- 新文案走 `i18n.T` / `i18n.Tf`，英文条目同一提交补齐。
- 只用无窗口测试、快照和本地测试服务器验证。不启动澜流，不改系统代理与 TUN，自动测试不访问公网。
- 本分支已合入 `fix/ui-polish`（到 6cdcdeb），在它的手机布局上改。

## 设计

### 1. 页面
```text
检测                    出口 [东京 03 ▾]  复制报告  导出报告  [重新检测]
┌──────────────────────────────────────────────────────────────────┐
│ 本机泄漏   查本机，与所选出口无关        4 项正常 · 15:09:35   ↻  │
│ › ● DNS        正常   系统 DNS 请求经过澜流                       │
│ › ● IPv6       正常   本机没有可用的公网 IPv6                     │
│ › ● WebRTC     正常   WebRTC（UDP）流量经过澜流，出口 203.0.113.10 │
│ › ● DNS 对比   正常   系统解析器的结果与内核或公共 DNS 一致        │
├──────────────────────────────────────────────────────────────────┤
│ 出口 IP · 东京 03          证据 9 / 10 · 3 / 3 个来源 · 15:09:38 ↻ │
│ › ● 地址       203.0.113.10 · 日本 东京                          │
│ › ● 网络类型   Example Cloud AS64500 · 机房                      │
│ › ● 地区       一致   4 份证据都判定为日本                        │
│ › ● 风险       IPPure 18 / 100 · IPQuery 0 / 100                 │
│ › ● 网段名单   未命中 Tor、AWS、Google Cloud 等 5 份名单          │
│ › ● 登记与路由 203.0.113.0/24 · AS64500 · RPKI 有效               │
│ › ● 双栈       IPv4 可用 · IPv6 本轮未测到                        │
│ › ● 连接耗时   建链与握手 210 ms · 首字节 95 ms                   │
│ › ● 数据来源   Cloudflare、IPQuery、IPPure 均已返回               │
├──────────────────────────────────────────────────────────────────┤
│ 服务解锁 · 东京 03                       8 / 10 可用 · 15:09:41 ↻ │
│   ● ChatGPT    可用     日本    320 ms                           │
│   ● Netflix    仅自制剧 日本    510 ms                           │
│   …共 10 行                                                      │
├──────────────────────────────────────────────────────────────────┤
│ 更多服务 · 只看能否连上                                  [启用]    │
├──────────────────────────────────────────────────────────────────┤
│ 稳定性与历史 · 东京 03                                           │
│ › ● 三轮复测   未检测  间隔 15 秒测三轮，看出口是否变化   [开始]   │
│ › ● 历史       未启用  只在本机记录，可随时清除           [启用]   │
└──────────────────────────────────────────────────────────────────┘
检测会经所选出口访问 Cloudflare、IPQuery、IPPure、登记机构、RIPEstat 和上列服务，不登录账号。[检测设置]
```

- **初始状态就画出全部行**：未检测的行是灰点加「未检测」，说明列写这一行查什么。不再使用整页空状态，用户不点按钮也能看到页面包含哪些内容。
- **主按钮**只有一个，在标题栏：没有任何结果时「开始检测」，有结果时「重新检测」，进行中变为「停止」。每组标题行右侧的 ↻ 只重跑这一组，是轻量按钮。出口名再长也不能把标题栏的按钮挤出窗口：下拉框有宽度上限，名称省略，悬停看全名。
- **没手动选过出口时**跟随主代理组的当前节点；从本页开始一轮后，页面停在这一轮的出口上，离开检测页再进来才恢复跟随，否则主代理组中途换节点会让刚得到的结果从页面上消失。
- **附加对比域名**的输入框移到「DNS 对比」行的明细里，未检测时也能展开填写。`ProbeAll` 和本机泄漏组的 ↻ 都使用它。
- **进行中**逐行更新：某行没出结果前显示旋转指示，已出结果的行立即可看。
- **本机泄漏**：四行，沿用现有明细与「前往设置」链接。不显示 `LeakItemIPType`，它与「出口 IP」组重复。IPv6 行的明细增加 NAT64 / DNS64 一项（§7）。
- **出口 IP**：只有一个地址时如上图。多个地址时按地址分块；同一地址族有多个地址时，前面先有一行黄点「观察到 N 个出口地址」。IPv4 和 IPv6 各一个是正常的双栈，不提示。双栈测试看到的新地址同样单独成块。每块标题写地址、IPv4 / IPv6 和看到它的来源，块内是网络类型、地区、风险、网段名单，以及做过查询的登记与路由；「双栈」「连接耗时」「数据来源」始终各只有一行，在组末尾。
- **没有得到地址时**：地址行写明原因；出口缓存里有上次的地址时，另写「上次测到 <地址>（<时间>），本轮未确认」，只附本地库的归属，不显示评分，也不显示任何「正常」或「一致」的结论。
- **数据来源明细**：每个来源一行，写状态、看到的地址、耗时、近期成功率、暂停或限流到何时；再写本地地理库与 ASN 库的时间，超过 30 天标「较旧」，未安装时写「本地库未安装」并给出前往设置的链接。
- **被关闭或未启用的能力仍占一行**，写「未启用」并给出启用链接，用户在页面上就能看到全部能力。
- **服务解锁**：每行直接写结果、地区、耗时、说明，不需要展开。没测成的（失败、已停止）不能算进「不可用」：组标题另写「N 项未测到」，全部没测成时只写「未测到」。
- **圆点颜色**：风险行按各来源中最高的一档取色（沿用现有 35、70 两个分界），文字始终分列各来源的分数。机房、来源矛盾、地区不一致、RPKI 无效、命中云网段为黄；命中 Tor 或 DROP 为红；未知、未检测为灰。
- **内核未启动**：本机泄漏组显示「需要内核运行」，之前的结果改成灰点并写明是上次的结论和时间；所选出口是直连时另外两组仍可检测。
- 折叠行高 32，服务解锁行高 28（与 `DESIGN.md` §4.3 的列表行、表格行一致），超出时在列表框内滚动；默认窗口 1180 × 780 下，「本机泄漏」和「出口 IP」两组（单地址）不滚动即可看完。
- **检测设置**：标题栏「检测设置」打开对话框（手机在「⋯」里），见 §9。

手机（`env.PhoneUI && e.Phone`）：同样的组、同样的顺序，标题栏只留返回、标题和「⋯」（复制报告、导出报告，没有报告时禁用），下面依次是出口行（点开选择）、整宽主按钮、列表。每行两行文字，可点区域 ≥ `env.TouchSize`。离开检测页（切到别的标签或页面）时收起推入的出口列表，再次进入时看到的是检测页本身；页面为此实现外壳会调用的 `Hidden()`，它可能在应用转入后台时从非界面线程调用，不得与绘制产生数据竞争。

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
- 解锁状态新增 `UnlockReachable`（「可达」）、`UnlockChallenge`（「需要验证」），只给「更多服务」使用。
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
      ⑤ 至少有一个地址 → 并行：10 项解锁（及更多服务）｜双栈｜登记与路由
         一个也没有 → 这几项记为「出口不可用」，不再请求
      ⑥ 记入历史（启用时）
    → 关闭空闲连接，释放 probeExitMu
```
- 每个阶段的计时从拿到锁后开始。现在 `probeUnlock` 把等锁的时间算进自己的 30 秒，两项连着跑时会被提前截断。
- 单请求超时：Trace 与 ipify 8 秒，IPQuery、IPPure、RDAP 6 秒，RIPEstat 10 秒（实测 RPKI 要 1.7–7.2 秒），解锁沿用 10 秒。
- 前三步最多 5 个请求：回显 ≤ 2，风险 2，另有 1 次重试由两个风险来源共用。只有超时和 5xx 可重试；429、401、403、格式错误不重试。
- 暂停来源：同一来源连续 3 次临时失败（超时、5xx、网络错误）后暂停 15 分钟；到时下次检测试一次，仍失败则暂停 1 小时；成功即清零。429 按 `Retry-After` 暂停（没有时 15 分钟，最长 1 小时）。暂停中不发请求，记 `SourcePaused`。适用于 ipify、IPQuery、IPPure、RDAP、RIPEstat，不适用于 Cloudflare（它是主回显）。节点本身不通时不计入：同一轮没有任何来源成功，就不算来源的失败。只存在内存里。
- 登记与路由只查主地址和另一地址族的第一个地址，最多两个地址；每个地址 RDAP 1 次（跳转最多 2 次）、network-info 1 次、RPKI 最多 3 个 ASN。同一轮内这两个来源各自并发 1。双栈、登记、路由、PTR 合计最多 30 秒（与解锁相同），到时未完成的记 `SourceTimeout`，已得到的保留；这种超时不算来源的连续失败。
- 响应体上限 64 KB（RDAP 与引导表 512 KB），超过即为 `SourceInvalid`，不解析截断的内容。重定向只允许到同一主机的 HTTPS 地址；RDAP 只允许到五大登记机构的主机。
- 登记与路由的结果只在内存里缓存：RDAP 7 天、路由与 RPKI 6 小时，最多 64 个地址。明细写明查询时间。其他来源不缓存。
- 每轮有自己的编号，写结果和写出口缓存前都核对。停止、内核停止或重启或异常退出、任何热重载（切订阅、改 TUN 等）、切换模式、网络变化与唤醒、用户断开全部连接、更新代理集合后所测节点已不存在，都会结束本轮，之后到达的结果丢弃。结束只做取消和编号作废，不等待。
- 停止后：已得到的结果保留；未完成的来源记 `SourceCanceled`，未完成的解锁项记 `UnlockError` 加说明「已停止」；本机泄漏保留上一次结果。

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
- NAT64 / DNS64：用系统解析器查 `ipv4only.arpa` 的 AAAA。系统 DNS 由澜流接管时答案不可信，写「由澜流接管，未判断」。
- `LeakItemIPType` 明细里「澜流本身不访问这些网站」已不属实，删掉这句。

### 8. 名单
| ID | 地址 | 刷新 / 过期 | 最少条数 | 默认 |
|---|---|---|---|---|
| `tor` | `https://check.torproject.org/torbulkexitlist` | 6 小时 / 24 小时 | 300 | 关 |
| `aws` | `https://ip-ranges.amazonaws.com/ip-ranges.json` | 1 天 / 7 天 | 8000 | 关 |
| `google` | `https://www.gstatic.com/ipranges/cloud.json` | 1 天 / 7 天 | 500 | 关 |
| `oracle` | `https://docs.oracle.com/en-us/iaas/tools/public_ip_ranges.json` | 1 天 / 7 天 | 500 | 关 |
| `cloudflare` | `https://www.cloudflare.com/ips-v4`、`ips-v6` | 1 天 / 7 天 | 8 与 3 | 关 |
| `apple` | `https://mask-api.icloud.com/egress-ip-ranges.csv`（12 MB） | 3 天 / 14 天 | 100000 | 关，单独启用 |
| `drop` | `https://www.spamhaus.org/drop/drop_v4.json`、`drop_v6.json`、`asndrop.json` | 1 天 / 48 小时 | 500、20、100 | 关，单独启用 |

- 前五份作为一组「官方网段与 Tor」一起启用（约 3.3 MB）。启用时立即下载；之后只在点「开始检测」或「立即更新」时刷新到期的名单，刷新不阻塞检测，下载完用新名单重新比对本机已有的结果。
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
    NetworkLists, AppleRelay, SpamhausDROP bool // 默认 false
    MoreServices bool // 默认 false
    History      bool // 默认 false
}
```
手机上是推入的一页（按 `docs/phone-ui.md` 对长内容的规定）。对话框分四组：在线来源、本地名单（条数、大小、更新时间、错误、「立即更新」）、更多服务、历史（「清除历史」要先确认）。每个开关下写清会访问谁、会让对方看到什么。关闭来源后下一轮生效。

### 10. 更多服务
只判断能否连上，单独计数，不混进「8 / 10 可用」：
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

都不跟随跳转，用澜流自己的 User-Agent，不带凭据，不重试。`cf-mitigated: challenge` 写「需要验证」，451 写「因法律原因不可用」，403 写「拒绝访问，原因不明」，429 写「限流」。403 不推断为地区限制。不填判定地区。

### 11. 稳定性与历史
- 三轮复测：每轮新建连接，请求 Trace（失败时 ipify）。轮与轮之间释放探测组，每轮重新选定节点。结果写有效轮数、不同地址数、变化次数和耗时范围；失败的轮不算换过地址。地址只与同一地址族的上一次比较：ipify 只返回 IPv4，双栈出口一次回显 IPv6、一次回显 IPv4 不是出口变了，历史同理。只写观察到的事实，例如「3 轮有效，地址未变」，不写「固定 IP」。
- 历史默认关闭。启用后，`ProbeAll`、`ProbeIP(…, true)` 和每轮复测各记一条。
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

## 已拍板决策
| # | 决策 | 理由 |
|---|---|---|
| 1 | 单列列表，三组，先结论后明细（用户 2026-12-23 选定） | 沿用泄漏检查已有的写法，桌面和手机用同一结构 |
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
| 12 | 名单、更多服务、历史默认关闭，但在页面上占一行并可就地启用（默认，可改） | 方案要求由用户启用；占一行才能让用户看到有这个能力 |
| 13 | Spamhaus 与 Apple 各自单独启用（默认，可改） | DROP 本意是拦截流量，用来标注出口属于延伸用途；Apple 文件大 |
| 14 | 名单放缓存目录，历史放数据目录（默认，可改） | 名单可重新下载，历史不能被系统随意清掉 |
| 15 | 登记与路由查询走所选出口，不走本机直连（默认，可改） | 否则登记机构会同时看到本机 IP 和所查出口，把两者关联起来。PTR 同理：经内核 DNS 查询会从本机直连发给 DNS 服务商，所以改用已在访问的 Cloudflare，经同一出口查 |
| 16 | 双栈用 Cloudflare 的字面地址（默认，可改） | 不增加第三方；实测 IPv4 端证书有效，ipify 的 IPv6 端点两次失败 |
| 17 | 默认窗口只保证前两组不滚动（默认，可改） | 能力增加后全部行放不进一屏，缩小字号会违反 DESIGN.md |
| 18 | 报告默认打码，完整版单独确认（默认，可改） | 原方案第 08 节要求；报告常被贴到公开的地方 |
| 19 | 不做离线、快速、标准、深度四种模式；断网时显示上次已知地址和本地证据（默认，可改） | 用户选了「每次都发」；上次已知地址覆盖了离线查看的用途 |
| 20 | 来源评分不缓存，登记与路由在内存中缓存（默认，可改） | 原方案允许缓存评分，但用户要求每次都发，缓存会让结果看起来像本轮测得 |
| 21 | 代理集合（proxy-provider）里的节点与普通节点一样可以检测；所选出口找不到时写明「找不到」，不悄悄换成直连 | 内核的 `/proxies` 不列代理集合的节点，只看它会把当前节点当成不存在并改测本机直连，既得到错误的结论，又把本机公网 IP 交给第三方 |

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
- [ ] `TestProbePageAllRows`：新打开的页面不点任何按钮就能看到全部组标题、4 + 9 + 10 行、「更多服务」和「稳定性与历史」，且没有调用任何检测接口
- [ ] `TestProbePageOneRun`：点一次「开始检测」后三组都有结果，`ProbeAll` 只被调用一次
- [ ] `TestProbePageFits`：1180 × 780 下单地址结果的「数据来源」行可见；1000 × 680 下只有列表滚动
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
