# 新版本提示与更新内容弹窗
状态：已完成，遗留和没验证的见文末「完成情况」

## 目标
现在每天启动时会自动检查一次新版本。发现新版本后只弹一个 4 秒的提示条，错过就只能自己到「设置 › 常规 › 关于」里找，也看不到新版本改了什么。

做完后：
- 发现新版本后，窗口里一直有一个「NEW」标记（桌面在侧栏顶部，手机在「设置」标签上），直到新版本装上为止。
- 点「NEW」弹出更新内容弹窗：版本号、这个版本的更新说明（Markdown），按钮有「前往发布页」「稍后」「下载并重启」（安卓为「下载并安装」）。
- 更新说明来自仓库根目录新增的 `CHANGELOG.md`：发布时 mygo 把 `## <版本>` 这一节签进更新清单，桌面版随检查一起拿到，不另发请求；安卓版从这次发布的附件里取，并用 `SHA256SUMS.txt` 校验。
- 发布流程保证每个版本都写了更新说明：`CHANGELOG.md` 没有这个版本的节就不能发布。

举例：用户装的是 0.1.37。启动时检查到 0.1.38，左下角弹出「Lanflow 有新版本 0.1.38」，同时侧栏顶部出现「NEW」。用户当时没理会。半小时后点「NEW」，弹窗里列出 0.1.38 的新增功能和修复。点「下载并重启」后弹窗里显示下载进度，下完后按钮变成「重新启动」。

## 非目标
- 不做「跳过此版本」「不再提醒」。用户可以照旧关掉「自动检查更新」。
- 不补写 0.1.37 及更早版本的更新说明。
- 不在托盘菜单、托盘面板和系统通知里加新版本入口。
- 不改 mygo 的更新机制，也不改更新清单格式（`update-<平台>.json` 的 `notes` 字段 mygo 已经有）。
- 不显示更新说明里的远程图片。
- iOS 不做：iOS 没有应用内更新。

## 约束
- 新版本状态只在一处：`settings.Page` 的 `update`（`updateState`）。侧栏标记、弹窗和「关于」里的行都读它，避免出现几份状态不一致。
- 桌面版的更新说明只从 mygo 的 `Update.Notes` 取，不访问 GitHub API（匿名每小时只有 60 次，`cores_releases.go` 已经在用）。
- 安卓版取更新说明的网络请求沿用 `androidUpdater` 现有的线路：先走代理，再走镜像，最后直连（`routes`）。取说明失败不算检查失败：照常报告有新版本，只是说明为空。
- 面向用户的新文字都走 `i18n.T` / `i18n.Tf`，英文条目放在新文件里（见任务卡），并通过 `go test ./internal/i18n`。
- 主机上只跑改动包的 `go test`，不跑 `./...`，不在主机上启动 Lanflow（见 memory）。

## 设计

### 1. 更新说明从哪来
| 平台 | 来源 | 时机 |
|---|---|---|
| macOS / Windows / Linux（自更新版） | `mygo.Update.Notes`，即 `update-<平台>.json` 的 `notes`，与清单一起签名 | 随 `Updater.Check` 一起拿到 |
| 安卓 | 发布附件 `release-notes.md`（内容就是 `CHANGELOG.md` 里这个版本的节），按 `SHA256SUMS.txt` 里的哈希校验 | `androidUpdater.Check` 找到新版本后，再取一次 |

`CHANGELOG.md` 的格式就是 mygo `update.ReleaseNotes` 认的格式：`## 0.1.38`（后面可以跟日期，也可以写成 `## [0.1.38]`），节内容到下一个 `## ` 为止，去掉首尾空白。节里用 `### 新增功能` 这类小标题分类。

### 2. settings 包的接口变化
```go
// Update 新增：
type Update interface {
    Version() string
    Notes() string // 这个版本的更新说明（Markdown），可能为空
    Install(ctx context.Context, progress func(downloaded, total int64)) error
}

// Page 新增导出：
type UpdateInfo struct {
    Version    string // "" = 没有发现新版本
    Notes      string
    Installing bool
    Done, Total int64 // 下载进度，Total 为 0 表示未知
    Installed  bool   // 已下载就位，等重启生效（安卓：等系统安装）
    Err        string // 最近一次失败
}
func (p *Page) UpdateInfo() UpdateInfo       // 在 p.mu 下拷一份
func (p *Page) InstallAppUpdate()            // 即现有 installAppUpdate，导出
func (p *Page) RelaunchForUpdate()           // 「重新启动」按钮现有的行为
func (p *Page) SetShowUpdateNotes(fn func()) // 由 Shell 设置；「关于」里的「查看更新内容」调用它
func (p *Page) SetOnUpToDate(fn func())      // 由 Shell 设置；任何一次检查（自动或手动）成功且没有新版本时调用，在后台 goroutine 上；检查出错时不调用
func ReleasePageURL(version string) string   // repoURL + "/releases/tag/v" + version（去掉重复的 v）
```
- `CheckAppUpdate(quiet bool, found func(version string))` 的签名不变：Shell 在回调里只需要知道「有了」，内容从 `UpdateInfo()` 读。
- 「关于」的「应用更新」行：有新版本时（桌面和手机都是），在现有按钮旁边或下面加一个「查看更新内容」，调用 `SetShowUpdateNotes` 设进来的函数；没设时不显示。

### 3. 安卓取更新说明
- `androidUpdater.Check` 已经下载了 `releases/latest/download/SHA256SUMS.txt` 并从里面找到 APK 和版本号。新增：如果 `SHA256SUMS.txt` 里有 `release-notes.md` 这一行，就按版本号下载 `releases/download/v<版本>/release-notes.md`（用版本号而不是 `latest`，因为 `latest` 两次请求之间可能变），校验 SHA-256 一致后作为 `Notes()`。
- 大小上限 256 KB；超过上限、下载失败、哈希不符都返回空说明，记一行日志，不报错。
- 没有这一行（旧版本的发布）时不发请求，说明为空。

### 4. 「NEW」标记
- 显示条件：`UpdateInfo().Version != ""`，并且设置页已经创建。不论这个版本是启动时自动检查发现的，还是用户手动点「检查更新」发现的，都显示。装好并重启后，新进程里没有这个状态，标记自然消失。
- 桌面：侧栏顶部、窗口按钮那一条的右侧，一个小胶囊按钮，文字「NEW」，强调色背景；悬停提示「Lanflow 有新版本 %s，点击查看更新内容」；无障碍标签同提示。这一条现在是拖动窗口的区域（`DragWindow`），按钮必须能点，不能变成拖动窗口；mygo 里子元素做不到时，就把胶囊放在拖动区域之外的同一行。没有自绘标题栏时（这一条只有 10 pt 高），胶囊放在搜索框上方单独一行。
- 手机：底部「设置」标签的角标显示「NEW」。抓包解密正在进行时，角标仍显示「•」（安全提示优先，见 capture.md §7.2）。手机上从「设置 › 关于 › 查看更新内容」打开弹窗。
- 启动时的提示条：按钮从「前往设置」改为「查看更新内容」，点了打开弹窗；正文改为「点击查看更新内容，或稍后点侧栏顶部的 NEW」（手机：「…或稍后在设置里查看」）。

### 5. 更新内容弹窗
用 `env.Dialog`（与「查看详情」弹窗同一套），宽 520。
- 标题：「新版本 %s」。标题旁的小字：「当前为 %s」。
- 正文：`markdown.View` 渲染 `Notes`，放在可滚动区域里，高度超过窗口时滚动。链接点了用系统浏览器打开；图片不加载（只显示替代文字）。`Notes` 为空时显示「这个版本没有附更新说明，可在发布页查看。」
- 按钮（从左到右；三个按钮这一句已被 [dialogs](../dialogs/spec.md) 决策 6 取代：「前往发布页」改为内容最后一行「在浏览器中查看全部更新」，按钮只剩「稍后」和主按钮）：
  - 「前往发布页」：`mygo.Shell.OpenExternal(ReleasePageURL(version))`，弹窗不关。
  - 「稍后」：关闭弹窗，标记保留。
  - 主按钮，跟着 `UpdateInfo` 变：
    | 状态 | 主按钮 |
    |---|---|
    | 发现新版本 | 「下载并重启」（安卓「下载并安装」），点了调 `InstallAppUpdate`，弹窗不关 |
    | 下载中 | 换成进度条 + 「正在下载 %d%%」，不可点 |
    | 已下载（桌面） | 「重新启动」，调 `RelaunchForUpdate` |
    | 已下载（安卓） | 「点击安装」，再次调 `InstallAppUpdate`（与「关于」里一致） |
  - `Err` 不为空时，在按钮上方用红字显示。
- 弹窗关闭后，下载照常在后台进行，进度在「关于」和重新打开的弹窗里都看得到。

### 6. 每日检查与「已发现」记录
现在：`update-check` 文件只记上次检查时间，24 小时内不再检查。问题：今天发现了新版本，用户没装就退出，明天之前再打开，标记不会出现。

改为：`update-check` 文件第一行仍是时间（RFC3339），检查发现新版本时写第二行 `found <版本>`。启动时如果没到 24 小时，但第二行记的版本比当前版本新，仍然检查一次（mygo 的检查只是下载发布附件里的 `update-<平台>.json`，不占 API 次数）。检查成功且没发现新版本时（`SetOnUpToDate` 的回调，自动和手动检查都算）删掉第二行；检查出错时不动。旧格式（只有一行）照常读。

### 7. 发布流程
- 新增 `CHANGELOG.md`，第一节是 `## 0.1.38`，写入这个功能本身。
- 新增 `scripts/check-changelog.sh <版本>`：用与 mygo `ReleaseNotes` 相同的规则取出这一节，输出到标准输出；为空就退出码 1，并在标准错误提示「在 CHANGELOG.md 加 `## <版本>` 一节」。
- `release.yml` 的 `validate` 任务加一步「Require release notes in CHANGELOG.md」：用 `mygo.json` 的版本跑这个脚本。理由：mygo 在各平台构建时才会发现缺失，那时已经跑了几十分钟。
- `release` 任务：用同一个脚本把这一节写成 `artifacts/release-notes.md`（在生成 `SHA256SUMS.txt` 之前，这样它会被计入校验和），作为附件发布；发布说明 `release-body.md` 开头加「### 更新内容」+ 这一节，再接原有的「下载哪个文件」。
- `release-body.md` 里「安卓版不会在应用内提示更新」这句已不准确，改为「安卓版会在应用内提示更新，也可以下载后直接覆盖安装，设置和订阅都会保留」。
- `docs/development.md`「发布」步骤加一条：改版本号的同一个提交里写 `CHANGELOG.md` 的 `## <版本>` 一节。

## 已拍板决策
| # | 决策 | 理由 |
|---|---|---|
| 1 | 更新说明来自仓库的 `CHANGELOG.md`，经 mygo 签进更新清单（用户 2026-12-16 选定） | 内容写给用户看，与更新包一起签名、不另发请求、不受 GitHub API 限额影响；缺了就发不出版本，等于强制写说明 |
| 2 | 不做 GitHub Release 正文兜底（用户 2026-12-16 选定） | 有决策 1 和发布检查，每个新版本都有说明；兜底只多代码 |
| 3 | 新版本状态只保存在 `settings.Page.update`，Shell 通过 `UpdateInfo()` 读 | 「关于」行、标记、弹窗三处一致，不会出现弹窗说已下载而「关于」还在下载的情况 |
| 4 | 弹窗里直接下载并显示进度，不跳转到设置页（默认，可改） | 用户在弹窗里点了下载，就应该在原地看到结果 |
| 5 | 安卓从发布附件 `release-notes.md` 取说明，用 `SHA256SUMS.txt` 校验，按版本号的地址下载（默认，可改） | 安卓不走 mygo 清单；附件和 APK 走同一条下载线路；校验和保证内容没被改；按版本号取避免两次请求之间 `latest` 变了 |
| 6 | 取安卓说明失败时不报错，只是说明为空（默认，可改） | 说明是附加信息，不能因为它取不到就不提示新版本 |
| 7 | 桌面标记放在侧栏顶部窗口按钮那一条（默认，可改） | 与参考图（Clash Verge）位置一致，任何页面都看得到；侧栏「设置」项已经有快捷键提示，再加角标太挤 |
| 8 | 手机上抓包解密进行中时，「设置」角标仍显示「•」而不是「NEW」（默认，可改） | 解密中是安全提示，优先级更高 |
| 9 | 上次检查发现过新版本、还没装时，每次启动都检查（默认，可改） | 否则 24 小时内重开窗口标记就丢了；这次检查只下载一个小 JSON |
| 10 | 不做「跳过此版本」（默认，可改） | 先满足提示和查看；不想看提示可以关自动检查 |
| 11 | 更新说明里的图片不加载（默认，可改） | 打开弹窗不应向第三方地址发请求 |
| 12 | settings 用 `SetOnUpToDate` 回调告诉 Shell「检查成功且没有新版本」，Shell 据此删掉 `found` 行；检查出错不删（用户 2026-12-16 选定） | 离线等失败不能丢掉已发现的记录；手动检查得到「已是最新版本」也应清掉记录 |

## 开放问题
| # | 问题 | 不决定时的默认 |
|---|---|---|
| 1 | `CHANGELOG.md` 的分类小标题用哪几个？ | 「新增功能」「优化改进」「问题修复」三个，没有内容的不写 |
| 2 | 0.1.38 发布前，`main` 上其他已合并的改动是否也写进 `## 0.1.38`？ | 本功能的 T03 只写本功能这一条；发布前由发版的人补全 |

## 验收标准
- [ ] `go test ./internal/view/settings -run 'AppUpdate|AndroidUpdate|ReleaseNotes|UpdateInfo'` 通过，其中新增：
  - `TestUpdateInfoNotes`：假的 Updater 返回带 `Notes` 的更新，`CheckAppUpdate` 后 `UpdateInfo()` 有版本号和说明；`InstallAppUpdate` 过程中 `Installing`、`Done/Total` 变化，完成后 `Installed`。
  - `TestAndroidReleaseNotes`：本地 HTTP 服务器提供 `SHA256SUMS.txt`（含 APK 与 `release-notes.md`）和 `releases/download/v<版本>/release-notes.md`；哈希一致时 `Notes()` 为文件内容；哈希不符、超过 256 KB、404、`SHA256SUMS.txt` 里没有这一行这四种情况下 `Check` 不报错、`Notes()` 为空，且没有这一行时不发出说明请求。
  - `TestReleasePageURL`：`0.1.38` 和 `v0.1.38` 都得到 `https://github.com/Owlbay/lanflow/releases/tag/v0.1.38`。
- [ ] `go test ./internal/view -run 'Update|Sidebar|Phone'` 通过，其中新增：
  - `TestUpdateBadgeAndDialog`：设置页有新版本后，桌面侧栏出现可点的「NEW」；点击后弹窗显示版本、说明文字和三个按钮；点「稍后」后弹窗关闭、标记仍在；点「下载并重启」后假 Updater 的 `Install` 被调用。
  - `TestUpdateBadgePhone`：手机「设置」标签角标为「NEW」；抓包解密进行中时为「•」。
  - `TestUpdateCheckDueFound`：`update-check` 记了比当前新的 `found` 版本时，24 小时内也判定要检查；`SetOnUpToDate` 回调触发后第二行被删除，检查出错时第二行保留；只有一行的旧文件照常读。
  - `TestUpdateToastOpensDialog`：启动检查发现新版本时，提示条的按钮是「查看更新内容」，点了打开弹窗。
- [ ] `go test ./internal/i18n` 通过（新文字都有英文）。
- [ ] `go vet ./internal/view/... ./internal/i18n`；`GOOS=windows go build ./...`、`GOOS=linux go build ./...`、`GOOS=android GOARCH=arm64 go build ./internal/view/...` 通过。
- [ ] 在 `CHANGELOG.md` 删掉 `## 0.1.38` 一节后，本地运行 validate 新步骤用到的脚本（`scripts/check-changelog.sh 0.1.38`）退出码非 0，并输出提示；恢复后退出码为 0、输出这一节的内容。
- [ ] 在 Parallels「macOS」虚拟机里，用一个把 `mygo.json` 版本改低的构建（或假的更新清单）启动 Lanflow：侧栏顶部出现「NEW」，点它弹出带说明的弹窗，「前往发布页」打开 `…/releases/tag/v<版本>`。

## 完成情况
2026-12-29 对照代码、测试和提交记录核对，代码已落地。任务卡等过程文件已删除，需要时查 Git 历史：`git show c2610ddc:specs/update-notes-dialog/`。

- 没有记录：虚拟机里点「NEW」。
- 与本文不同：手机上的标记在「更多」标签上，不在「设置」。安卓的编译命令要带 cgo，见 `docs/phone-android.md`「构建」。
