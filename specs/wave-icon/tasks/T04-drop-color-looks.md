# T04 移除应用图标的彩色配色
指派：sonnet　　依赖：T01、T02
背景：用户决定应用图标只留浅色和深色（spec §6、决策 15–17）。T01 已经重新生成过全部图，这张卡删掉 5 种彩色配色的生成、图片、选项和文档。依赖 T02 只因为两张卡都改 `docs/design.md`。
范围：
- 改 `scripts/icon/main.go`：删掉 `tints`、`tinted`、`paint`、`gray`、`plateLight`、`plateMid` 和 `main` 里对它们的调用，文件头注释里的 colored ones (tints) 一并改掉；`rgb` 类型 `waves.go` 还在用，保留
- 删 `internal/view/applogo/icon-{blue,teal,purple,red,orange}.png`、`system-{blue,teal,purple,red,orange}.png`；改 `applogo.go` 的 `Looks`；在 `internal/view/applogo` 加一个测试：`Set("orange")` 之后 `Chosen()` 是 `Auto`
- 改 `internal/view/settings/theme.go` 的 `logoNames`，`internal/view/settings/theme_test.go` 的 `TestThemeLogo` 改用 `dark`
- 删 `internal/i18n/en_view_theme.go`、`ja_view_theme.go`、`ko_view_theme.go` 里的「红色」「橙色」两条（先用 `git grep` 确认没有别处在用）
- 改 `docs/design.md` 设置表「应用图标（仅桌面）」一行、`docs/features.md` 的「应用图标配色（桌面）」、`docs/development.md` 图标表的 `applogo` 一行
- 不许碰：`scripts/icon/waves.go`、`plate-*.svg`、其余生成物、`internal/view/trayart/`、`internal/model/`（已存的旧值不迁移）、`specs/appearance/`、`CHANGELOG.md`
完成标准：
- [ ] `go run ./scripts/icon` 退出码 0，运行后 `git status --short` 里没有重新出现彩色图，其余生成物不变
- [ ] `ls internal/view/applogo/*.png` 只有 `icon-light`、`icon-dark`、`system-light`、`system-dark`
- [ ] `git grep -n -E 'tints|type tinted|paint\(' -- scripts/icon` 和 `git grep -n -E '"(blue|red|orange)"' -- internal/view/applogo internal/view/settings/theme.go ':!*_test.go'` 都无输出
- [ ] 新增的测试先看它失败一次：临时把 `orange` 加回 `Looks`，测试失败；去掉后通过
- [ ] `CGO_ENABLED=0 go test -shuffle=on ./internal/view/... ./internal/i18n/ ./scripts/...` 通过
- [ ] `go vet ./... && go tool mygo vet .` 通过
