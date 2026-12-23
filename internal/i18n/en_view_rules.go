package i18n

// English of the 规则 page and the rule form (internal/view/rules).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/rules/page.go
			"类型":   "Type",
			"内容":   "Content",
			"策略":   "Policy",
			"命中":   "Hits",
			"最近命中": "Last Hit",
			"启动内核后这里会显示当前生效的规则及命中次数。": "Once the core runs, the active rules and their hit counts show here.",
			"搜索规则": "Search rules",
			"自定义":  "Custom",
			"规则来源": "Rule source",
			"测试…":  "Test…",
			"输入域名或 IP，查看会命中哪条规则": "Enter a domain or IP to see which rule it hits",
			"自定义规则": "Custom Rules",
			"优先于订阅规则，修改后自动重新加载配置":                "Take precedence over subscription rules; the config reloads after changes",
			"还没有自定义规则。可点击「添加规则」，或在连接页选中一条连接后添加。": "No custom rules yet. Click “Add Rule”, or select a connection on the Connections page and add one from there.",
			"没有匹配的自定义规则":                         "No custom rules match",
			"命中 0":                               "0 hits",
			"命中 %s":                              "%s hits",
			"命中 %s|one":                          "%s hit",
			"规则操作":                               "Rule actions",
			"删除规则「%s」？":                          "Delete the rule “%s”?",
			"删除后会重新生成配置并让内核重新加载。":                "The config is regenerated and the core reloads it.",
			"规则已删除":                              "Rule deleted",
			"共 %d 条":                             "%d in total",
			"订阅规则":                               "Subscription Rules",
			"订阅中没有规则":                            "The subscription has no rules",
			"没有匹配“%s”的规则":                        "No rules match “%s”",
			"命中次数自上次加载配置起统计。「停用」只在本次运行有效，重新加载配置后恢复；要长期修改，请使用自定义规则或覆写。": "Hit counts start over each time the config is loaded. “Disable” lasts for this run only and is undone when the config reloads; for a lasting change use a custom rule or an override.",
			"%s 条":     "%s entries",
			"%s 条|one": "%s entry",
			"已临时停用":    "Temporarily disabled",
			"停用":       "Disable",
			"仅本次运行有效，重新加载配置后恢复": "For this run only; undone when the config reloads",
			"规则集": "Rule Sets",
			"订阅引用的 rule-providers，可单独更新": "The rule-providers the subscription references; each can be updated on its own",
			"%s · %s 条 · 更新于 %s":         "%s · %s entries · updated %s",
			"%s · %s 条 · 更新于 %s|one":     "%s · %s entry · updated %s",
			"规则集「%s」已更新":                 "Rule set “%s” updated",
			"经典":                         "Classic",
			"测试规则":                       "Test Rules",
			"域名或 IP，例如 www.google.com":   "Domain or IP, e.g. www.google.com",
			"域名或 IP":                     "Domain or IP",
			"测试":                         "Test",
			"测试会经内核实际访问一次该地址，再读取命中的规则。": "The test reaches the address once through the core, then reads the rule it hit.",
			"规则已变化，请重新测试。":              "The rules have changed; test again.",
			"%s 未命中任何规则":                "%s hit no rule",
			"内核没有报告命中的规则，可能是该地址无法访问。":   "The core reported no matched rule; the address may be unreachable.",
			"规则 #%d": "Rule #%d",
			"走向 %s":  "Goes to %s",

			// internal/view/rules/ruleform/form.go
			"规则已保存": "Rule saved",
			"编辑规则":  "Edit Rule",
			"走向":    "Goes to",
			"自定义规则排在订阅规则之前，保存后会重新生成配置并让内核重新加载。": "Custom rules come before subscription rules; saving regenerates the config and reloads the core.",
			"删除这条规则？": "Delete this rule?",
			"保存中…":    "Saving…",
			"请填写规则内容": "Enter the rule content",
			"请选择走向":   "Choose where it goes",
			"IP 段格式不正确，例如 192.168.0.0/16 或 2001:db8::/32":       "Invalid IP range; for example 192.168.0.0/16 or 2001:db8::/32",
			"IP 段格式不正确，例如 192.168.0.0/16（单个 IP 可写成 1.2.3.4/32）": "Invalid IP range; for example 192.168.0.0/16 (a single IP is 1.2.3.4/32)",
			"域名格式不正确，例如 example.com（不含协议、端口和路径）":                "Invalid domain; for example example.com (no scheme, port or path)",
			"关键字不能包含空格或逗号":                                      "The keyword cannot contain spaces or commas",
			"进程名不能包含空格或逗号":                                      "The process name cannot contain spaces or commas",

			// internal/app/settingsio.go
			"第 %d 条自定义规则「%s」（%s）": "custom rule %d “%s” (%s)",

			// internal/app/rulecontent.go
			"域名后缀已包含所有子域名，不支持通配符 * 和 +，请只写域名，例如 example.com":              "A domain suffix already covers every subdomain and takes no * or + wildcards; enter only the domain, for example example.com",
			"完整域名不支持通配符。要匹配它的所有子域名，请把类型改为「域名后缀」，内容写 %s":                   "A full domain takes no wildcards. To match all its subdomains, change the type to “Domain suffix” and enter %s",
			"完整域名不支持通配符 * 和 +。请写完整的域名，或把类型改为「域名后缀」，内容写 example.com 这样的域名": "A full domain takes no * or + wildcards. Enter the complete domain, or change the type to “Domain suffix” and enter a domain such as example.com",
			"关键字含有中文等非英文字符时不会命中任何域名，请改用英文关键字；中文域名请把类型改为「域名后缀」":            "A keyword with non-English characters never matches a domain; use an English keyword, or for an internationalized domain change the type to “Domain suffix”",
			"IPv4 映射地址的前缀长度不能小于 96，请直接写 IPv4 段，例如 %s/32":                  "The prefix length of an IPv4-mapped address cannot be below 96; enter the IPv4 range instead, for example %s/32",
		}
	})
}
