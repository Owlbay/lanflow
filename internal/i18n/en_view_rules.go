package i18n

// English of the 规则 page and the rule form (internal/view/rules).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/rules/page.go
			"类型":      "Type",
			"内容":      "Content",
			"策略":      "Policy",
			"命中":      "Hits",
			"命中|动词":   "hit",
			"最近命中":    "Last Hit",
			"全部状态":    "All Statuses",
			"搜索规则":    "Search rules",
			"自定义":     "Custom",
			"规则来源":    "Rule source",
			"订阅|分段":   "Subs", // a phone's segments
			"测试地址":    "Test Address",
			"自定义规则":   "Custom Rules",
			"优先于订阅规则": "Before subscription rules",
			"还没有自定义规则。也可以在连接页从一条连接添加。": "No custom rules yet. You can also add one from a connection on the Connections page.",
			"没有匹配的自定义规则":               "No custom rules match",
			"命中 %s":                    "%s hits",
			"命中 %s|one":                "%s hit",
			"订阅规则":                     "Subscription Rules",
			"订阅中没有规则":                  "The subscription has no rules",
			"没有匹配“%s”的规则":              "No rules match “%s”",
			"命中次数自上次加载配置起统计":           "Counted since the config was last loaded",
			"停用的规则在重新加载配置后恢复；要长期停用，请用自定义规则或覆写。": "Disabled rules come back when the config reloads; to disable one for good, use a custom rule or an override.",
			"按命中排序":                  "Sort by Hits",
			"%s 条":                   "%s entries",
			"%s 条|one":               "%s entry",
			"已临时停用":                  "Temporarily disabled",
			"停用":                     "Disable",
			"规则集":                    "Rule Sets",
			"规则集|类型":                 "Rule Set",
			"订阅中没有规则集":               "The subscription has no rule sets",
			"没有匹配“%s”的规则集":           "No rule sets match “%s”",
			"%s · %s 条 · 更新于 %s":     "%s · %s entries · updated %s",
			"%s · %s 条 · 更新于 %s|one": "%s · %s entry · updated %s",
			"规则集「%s」已更新":             "Rule set “%s” updated",
			"经典":                     "Classic",
			"域名或 IP":                 "Domain or IP",
			"测试":                     "Test",
			"测试会实际访问一次该地址。": "The test reaches this address once.",
			"规则已变化，请重新测试。":  "The rules have changed; test again.",
			"规则已变化，请重试。":    "The rules have changed; try again.",
			"没有读到规则，请重试。":   "The rules could not be read; try again.",
			"%s 未命中任何规则":    "%s hit no rule",
			"可能是该地址无法访问。":   "The address may be unreachable.",
			"规则 #%d":        "Rule #%d",
			"走向 %s":         "Goes to %s",

			// internal/view/rules/ruleform/form.go
			"规则已保存":   "Rule saved",
			"编辑规则":    "Edit Rule",
			"走向":      "Goes to",
			"请填写规则内容": "Enter the rule content",
			"请选择走向":   "Choose where it goes",
			"IP 段格式不正确，例如 192.168.0.0/16 或 2001:db8::/32":       "Invalid IP range; for example 192.168.0.0/16 or 2001:db8::/32",
			"IP 段格式不正确，例如 192.168.0.0/16（单个 IP 可写成 1.2.3.4/32）": "Invalid IP range; for example 192.168.0.0/16 (a single IP is 1.2.3.4/32)",
			"域名格式不正确，例如 example.com（不含协议、端口和路径）":                "Invalid domain; for example example.com (no scheme, port or path)",
			"关键字不能包含空格或逗号":                                      "The keyword cannot contain spaces or commas",
			"进程名不能包含空格或逗号":                                      "The process name cannot contain spaces or commas",

			// internal/app/settingsio.go
			"第 %d 条自定义规则「%s」（%s）": "custom rule %d “%s” (%s)",
			"这种写法原来不会命中，改写成 %s 后与另一条生效的规则内容相同，为保持原来的走向而跳过": "as written it never matched, and rewritten to %s it has the content of another rule that works; skipped to keep the traffic going where it did",

			// internal/app/rulecontent.go
			"域名后缀已包含所有子域名，不支持通配符 * 和 +，请只写域名，例如 example.com":              "A domain suffix already covers every subdomain and takes no * or + wildcards; enter only the domain, for example example.com",
			"完整域名不支持通配符。要匹配它的所有子域名，请把类型改为「域名后缀」，内容写 %s":                   "A full domain takes no wildcards. To match all its subdomains, change the type to “Domain suffix” and enter %s",
			"完整域名不支持通配符 * 和 +。请写完整的域名，或把类型改为「域名后缀」，内容写 example.com 这样的域名": "A full domain takes no * or + wildcards. Enter the complete domain, or change the type to “Domain suffix” and enter a domain such as example.com",
			"关键字含有中文等非英文字符时不会命中任何域名，请改用英文关键字；中文域名请把类型改为「域名后缀」":            "A keyword with non-English characters never matches a domain; use an English keyword, or for an internationalized domain change the type to “Domain suffix”",
			"关键字只能包含字母、数字、点、连字符和下划线，请只写关键字，不要带通配符、协议、端口或路径，例如 google":     "A keyword takes only letters, digits, dots, hyphens and underscores; enter just the keyword, without wildcards, scheme, port or path, for example google",
			"域名规则不会命中 IP 地址，请把类型改为「IP 段」，内容写 %s":                          "A domain rule never matches an IP address; change the type to “IP range” and enter %s",
			"IPv4 映射地址的前缀长度不能小于 96，请直接写 IPv4 段，例如 %s/32":                  "The prefix length of an IPv4-mapped address cannot be below 96; enter the IPv4 range instead, for example %s/32",

			"整理自定义规则失败":                  "Failed to optimize custom rules",
			"已整理自定义规则，移除 %d 条重复规则":       "Optimized custom rules and removed %d duplicate rules",
			"已整理自定义规则顺序":                 "Reordered custom rules",
			"发现 %d 条重复或被覆盖的自定义规则，整理后可避免无效匹配。": "Found %d duplicate or shadowed custom rules; optimize to avoid dead rules.",
			"一键整理":                       "Optimize",
		}
	})
}
