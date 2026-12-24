# T54 CI 上的界面测试不超时
指派：opus　　依赖：无

背景：`.github/workflows/ci.yml` 用 `go test -timeout 20m -race ./...`，整个任务上限 30 分钟。`internal/view` 的竞态测试现在在 18 核的本机上合计约 1900 秒；main 上 macOS 跑 375 秒。CI 的 macOS 约为本机的 1.8 到 2.9 倍，几乎肯定超时。以前的分析见 `specs/ui-redesign/reports/T29.md`（在主仓库 `/Users/tiantian/Desktop/project/lanflow/.worktrees/ui-redesign/specs/ui-redesign/reports/`，只读）。

要做到：
1. 先单独量 `go test -race ./internal/view` 和其他慢的界面包，写明当时的负载。
2. 去掉不必要的耗时（沿用 T29 的办法：看不见的窗口不画动画帧、重复建的外壳），不放宽断言、不删覆盖。
3. `ci.yml` 把界面测试分成几份并行，每份按最坏倍数估算也在 15 分钟以内。必须保证所有测试恰好跑一次：以后新增测试自动进入某一份，漏跑时任务失败。现有任务名 `Test (macos-15)`、`Test (ubuntu-24.04)`、`Test (windows-2022)` 保留；`-shuffle=on`、`-race`、失败时上传诊断都保留。
4. 分份的命令写成仓库里的脚本，本机也能跑；`docs/development.md` 写一句怎么用。
5. 不改别的任务，不加新的第三方 action。

另外查：main 上 Ubuntu 的任务已因 `TestProbeLinesWhole`、`TestColumns` 失败（Linux 的字比 macOS 宽约 3%，如「YouTube Premium」要 115、只有 111.8）。看本分支这两处还会不会失败；找一个不用 Linux 也能模拟「字宽 3–5%」的办法，把同类会失败的地方找出来并修好布局（给余量或换行），不靠放宽断言。找不到可靠办法就只修这两处，并在报告里写明没有验证的部分。

完成标准：
- [ ] 分份脚本在本机把全部测试各跑一次并通过；故意漏掉一个测试名时失败
- [ ] `ci.yml` 语法检查通过（有 `actionlint` 就用，没有就用 YAML 解析并人工核对，不下载工具）
- [ ] `go vet ./internal/... .`、`go tool mygo vet .`、`go test ./internal/view/...` 通过
