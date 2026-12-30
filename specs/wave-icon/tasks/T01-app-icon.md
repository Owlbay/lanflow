# T01 应用图标：生成器、源图和各平台产物
指派：opus　　依赖：无
背景：标志的主体。`scripts/icon` 现在读两份手写的家燕 SVG 再出各平台文件；这张卡让它按参数画出波浪和投影，重新生成全部产物。菜单栏图标和安卓的矢量图标不在这张卡里。
范围：
- 改 `scripts/icon/`：`main.go`（可拆出同包文件）、新增浅色和深色的底板片段、重新生成 `icon.svg`、`icon-dark.svg` 和 `out/` 下全部文件。画法和参数照 `specs/wave-icon/refs/draw.py`，产物的组成照 spec §2 的表
- 重新生成 `resources/icon.png`、`internal/view/applogo/icon-*.png`、`system-*.png`、`internal/platform/tunnel/android/kotlin/src/main/res/drawable-nodpi/ic_lanflow_logo.png`
- 改 `docs/development.md` 里讲图标的那一段（含「菜单栏图标是同一只燕子的单色剪影」一句，改成波浪）
- 不许碰：`internal/view/trayart/`、安卓 `res/drawable/*.xml`、`internal/view/applogo/*.go`、`mygo.json`、`scripts/build-ios.sh`、`specs/wave-icon/refs/`
- 可参照：现有 `scripts/icon/main.go` 的 `read`、`paint`、`fullBleed`、`crop`、`compile`
- 开放问题 1 没定时按默认（备选 1）做；开放问题 2 按默认处理，结果写进报告
完成标准：
- [ ] `go run ./scripts/icon` 退出码 0；紧接着再运行一次，`git status --short` 与第一次运行后相同（生成结果稳定）
- [ ] `resources/icon.png` 与 `specs/wave-icon/refs/icon-light.png`、`internal/view/applogo/system-dark.png` 与 `refs/icon-dark.png` 逐张打开比对，看不出差别
- [ ] `internal/view/applogo/icon-light.png`、`ic_lanflow_logo.png` 四边没有被切断的投影；`system-blue.png` 上三道白色波浪清楚
- [ ] `git grep -n -i swallow -- scripts/icon docs/development.md` 无输出
- [ ] `CGO_ENABLED=0 go test -shuffle=on ./internal/view/settings/ ./scripts/...` 通过
- [ ] `go vet ./scripts/... && go tool mygo vet .` 通过
- [ ] 报告里写明：`Assets.car` 是否重新编译成功、用什么看过它的浅色和深色外观；没看的写没看
