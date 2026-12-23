package view

import (
	"lanflow/internal/view/env"
)

// phoneProxiesSnapshots are 代理's frames (phoneSnapshots).
var phoneProxiesSnapshots = []snapshot{
	{name: "proxies", page: env.Proxies},
	{name: "proxies-group", page: env.Proxies, arg: "流媒体"},
	{name: "proxies-search", page: env.Proxies, arg: env.QueryArg("东京")},
	{name: "proxies-stopped", page: env.Proxies, prep: stopCore},
}
