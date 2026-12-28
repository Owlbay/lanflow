# 用 agent 管理 Lanflow

Lanflow 的后台服务在本机提供一个只有当前用户能连接的接口（macOS `~/Library/Application Support/Lanflow/run/lanflow.sock`，Windows 命名管道 `\\.\pipe\lanflow-<用户 SID>`），不开 TCP 端口。同一个可执行文件提供两个客户端：

- **`lanflow mcp`**：stdio MCP 服务，供 Claude Desktop、Claude Code 等使用。在「设置 › Agent」点「复制 MCP 配置」，粘贴到 `claude_desktop_config.json` 或项目的 `.mcp.json`；或复制 `claude mcp add` 命令在终端运行。macOS 上的配置形如：

  ```json
  {
    "mcpServers": {
      "lanflow": {
        "command": "/Applications/Lanflow.app/Contents/MacOS/Lanflow",
        "args": ["mcp"]
      }
    }
  }
  ```

  工具由接口的方法清单生成，另有组合工具 `route_domain`（让域名走某个节点或代理组：规则测试 → 生成规则 → 预览 → 应用 → 验证）、`diagnose_site`、`diagnose`、`switch_node`，以及与窗口里全局搜索（⌘K）对应的 `search`（一次查找节点、代理组、订阅、规则、覆写、设置字段和工具本身）。`search` 里运行中的规则按配置写法命名（`DOMAIN-SUFFIX`），用内核写法（`DomainSuffix`）也能搜到；`route_domain` 遇到同一域名已生效的自定义规则时在原位置更新，否则在最前面新增一条；内核不会命中的旧写法（如旧版保存的 `*.example.com`）保留不动，并在 `notes` 里说明可以删除；预览差异按规则实际所在的位置列出，规则内容的报错用 Lanflow 设置的语言。`verified` 表示域名命中的正是这次添加或已有的那条自定义规则。仓库里的 [`skills/lanflow/SKILL.md`](../skills/lanflow/SKILL.md) 是配套的 Claude skill（标准流程、常见请求、禁区）。
- **`lanflow ctl <命令>`**：命令行，默认输出 JSON，`--format table` 给人看：`status`、`proxies list|select|test`、`mode set`、`sub list|add|use|update`、`rule add|test`、`config get|set|apply`（`--dry-run` 输出差异）、`config sync status|apply`、`diag`、`undo`、`audit`，以及 `methods`（本机接口的方法清单与权限级别）和 `call <方法> [JSON 参数...]`（直接调用其中一个方法）。macOS 上可以 `ln -s /Applications/Lanflow.app/Contents/MacOS/Lanflow /usr/local/bin/lanflow`。Lanflow 没运行时以退出码 3 报错。

权限分级（[service-split.md](service-split.md) §4）：

- 读取状态、节点、规则、设置随时可用（规则的命中数超过 10 秒会先向内核更新一次）；返回的设置和订阅都经过与诊断导出相同的脱敏，订阅链接不会出现。
- 连接明细、日志原文、订阅原文、运行时配置属于敏感读取：MCP 每次会话需在 Lanflow 里确认；ctl 需加 `--reveal` 并确认。
- 修改配置时，每个 MCP 客户端第一次写入要你同意：Lanflow 在最前面时出一张卡片，不在最前面时发系统通知（通知发不出时直接打开窗口），点开后选「始终允许 / 仅本次 / 拒绝」，看到请求后 1 分钟内没有回答按拒绝处理。结果可在「设置 › Agent」撤销。ctl 由你本人在终端执行，不再询问。
- 安装权限组件、切换内核、删除订阅、导出/恢复备份等危险操作不向 MCP 开放；ctl 每次都要在 Lanflow 里确认。
- 每次写入都记入日志目录下的 `audit.log`（参数已脱敏）；`lanflow ctl undo`（或 MCP 的 `undo`）撤销本次运行中最近一次写入，覆盖设置、自定义规则、覆写、节点选择和当前订阅。
