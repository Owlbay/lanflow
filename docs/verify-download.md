# 校验安装包

每个 Release 附带 `SHA256SUMS.txt`。把它和安装包放在同一目录后：

```sh
shasum -a 256 -c SHA256SUMS.txt --ignore-missing     # macOS
sha256sum -c SHA256SUMS.txt --ignore-missing         # Linux、Git Bash
```

Windows PowerShell 可用 `Get-FileHash .\lanflow-setup-<版本>-amd64.exe -Algorithm SHA256` 与 `SHA256SUMS.txt` 中的值对照。

安装包由 GitHub Actions 构建并带有构建来源证明，可用 [GitHub CLI](https://cli.github.com/) 确认它出自本仓库的发布流程：

```sh
gh attestation verify lanflow-<版本>-arm64.dmg --repo Owlbay/lanflow
```

仓库在 `CCS-HQ/lanflow` 下时发布的旧版本（v0.1.20 及以前的部分版本），证明里记录的是当时的仓库名；按上面的命令校验不通过时，把 `--repo` 换成 `CCS-HQ/lanflow` 再试。
