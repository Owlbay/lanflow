# T03 CHANGELOG.md 与发布流程
指派：sonnet　　依赖：无
背景：spec §设计 1、7。更新说明的来源：新增 `CHANGELOG.md`，发布前检查这个版本有说明，发布时把说明作为 `release-notes.md` 附件（计入 `SHA256SUMS.txt`，安卓用它）并放到发布说明开头；更新开发文档。
范围：
- 要改：新建 `CHANGELOG.md`（顶部一句说明格式，然后 `## 0.1.38` 一节，按开放问题 1 的默认分类，写入「新版本提示与更新内容弹窗」这一条）；新建 `scripts/check-changelog.sh`（规则与 mygo `internal/update/update.go` 的 `ReleaseNotes` 一致：`## 0.1.38`、`## [0.1.38]`、`## 0.1.38 - 2026-12-20`、版本前的 `v` 都认；用 POSIX sh + awk，可执行权限）；`.github/workflows/release.yml`（`validate` 加检查步骤；`release` 任务在 `Generate SHA-256 checksums` 之前写 `artifacts/release-notes.md`，注意该任务的源码在 `src/` 下；`release-body.md` 开头加「### 更新内容」；改安卓那一句，见 spec §7）；`docs/development.md`「发布」一节加写 CHANGELOG 的步骤；`docs/design.md` §9 表格「应用自动更新」那行可补一句提示方式（可选）
- 不许碰：`internal/**`、`mygo.json`、其他 workflow
- 可参照：`release.yml` 里 `Require tag to match mygo.json version` 一步（取版本号的写法）和 `Write release notes` 一步；`scripts/check-helper-version.sh`（脚本风格）
完成标准：
- [ ] `scripts/check-changelog.sh 0.1.38` 退出码 0，输出这一节内容；`scripts/check-changelog.sh 9.9.9` 退出码 1，标准错误有提示
- [ ] 用临时文件测试三种标题写法都能取出，并且取到下一个 `## ` 为止（脚本可以接受第二个参数指定 changelog 路径，便于测试）
- [ ] `actionlint .github/workflows/release.yml` 通过（本机没有 actionlint 时用 `python3 -c 'import yaml,sys; yaml.safe_load(open(sys.argv[1]))' .github/workflows/release.yml` 并在报告里说明）
