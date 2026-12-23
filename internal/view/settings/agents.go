package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Agent 接入 (docs/service-split.md §4–§5), the Agent tab of the settings:
// the standing answers given to agents that asked to change the
// configuration through `lanflow mcp`, each revocable.

func (p *Page) agentSection(c *ui.Context, s model.Settings) {
	e := p.e
	e.Kit.Section(c, i18n.T("Agent 接入"), i18n.T("接入后 agent 可以查看状态和设置；修改前会先请你授权，并记入审计日志"), func() {
		e.Kit.Row(c, i18n.T("MCP 配置"), i18n.T("粘贴到 Claude Desktop 的 claude_desktop_config.json 或项目的 .mcp.json"), func() {
			copied := func(text string) func() {
				return func() {
					c.WriteClipboard(text)
					e.Toast(i18n.T("已复制"), false)
				}
			}
			env.Button(c.Key("mcp-copy-cmd"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("复制命令"), OnClick: copied(MCPCommand(executable()))})
			env.Button(c.Key("mcp-copy-json"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("复制 MCP 配置"), OnClick: copied(MCPConfig(executable()))})
		})
		if len(s.AgentGrants) == 0 {
			e.Kit.Row(c, i18n.T("已授权的 agent"), "", func() { valueText(c, i18n.T("无")) })
			return
		}
		for _, g := range s.AgentGrants {
			desc := i18n.Tf("始终允许修改配置 · %s", g.At.Local().Format("2006-01-02 15:04"))
			if !g.Allow {
				desc = i18n.Tf("已拒绝修改配置 · %s", g.At.Local().Format("2006-01-02 15:04"))
			}
			e.Kit.Row(c, g.Agent, desc, func() {
				env.Button(c.Key("agent-revoke-"+g.Agent), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("撤销"), OnClick: func() { p.revokeAgent(g.Agent) }})
			})
		}
	})
}

// revokeAgent forgets the answer for agent: its next write asks again.
func (p *Page) revokeAgent(agent string) {
	s := p.current()
	kept := make([]model.AgentGrant, 0, len(s.AgentGrants))
	for _, g := range s.AgentGrants {
		if g.Agent != agent {
			kept = append(kept, g)
		}
	}
	s.AgentGrants = kept
	p.save(s, "", nil)
}

// executable is the installed app's executable, which `lanflow mcp` runs
// (inside the bundle on macOS: Lanflow.app/Contents/MacOS/Lanflow).
func executable() string {
	exe, err := os.Executable()
	if err != nil {
		return "lanflow"
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe
}

// MCPConfig is the mcpServers entry for exe, as Claude Desktop
// (claude_desktop_config.json) and Claude Code (.mcp.json) read it.
func MCPConfig(exe string) string {
	cfg := map[string]any{"mcpServers": map[string]any{"lanflow": map[string]any{"command": exe, "args": []string{"mcp"}}}}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return string(b)
}

// MCPCommand is the Claude Code command that registers the server.
func MCPCommand(exe string) string {
	return "claude mcp add --scope user lanflow -- " + quoteMCPExe(exe, runtime.GOOS == "windows") + " mcp"
}

func quoteMCPExe(q string, windowsOS bool) string {
	if windowsOS {
		if strings.ContainsAny(q, " \t&|<>^()%!\"'") {
			return `"` + strings.ReplaceAll(q, `"`, `\"`) + `"`
		}
		return q
	}
	if strings.ContainsAny(q, " '\"$") {
		return "'" + strings.ReplaceAll(q, "'", `'\''`) + "'"
	}
	return q
}
