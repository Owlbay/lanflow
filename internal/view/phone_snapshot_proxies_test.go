package view

import (
	"lanflow/internal/view/env"
)

// phoneProxiesSnapshots are 代理's frames (phoneSnapshots).
var phoneProxiesSnapshots = append([]snapshot{
	{name: "proxies", page: env.Proxies},
	{name: "proxies-list", page: env.Proxies, prep: clickSegment("列表")},
	{name: "proxies-group", page: env.Proxies, arg: "流媒体"},
	{name: "proxies-auto", page: env.Proxies, arg: "自动选择", prep: fixedAuto},
	{name: "proxies-testing", page: env.Proxies, prep: proxiesTesting},
	{name: "proxies-chain", page: env.Proxies, prep: proxyChain},
	{name: "proxies-add", page: env.Proxies, prep: clickOnly("添加节点")},
	{name: "dialog-chain-error", page: env.Proxies, prep: chainError},
	{name: "proxies-search", page: env.Proxies, arg: env.QueryArg("东京")},
	{name: "proxies-stopped", page: env.Proxies, prep: stoppedWithNode},
	{name: "banner-chains", page: env.Proxies, prep: chainsBroken},
}, nodeDialogSnapshots...)
