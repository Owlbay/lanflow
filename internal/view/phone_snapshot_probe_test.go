package view

import (
	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// phoneProbeSnapshots are 检测's frames (phoneSnapshots).
var phoneProbeSnapshots = []snapshot{
	{name: "probe", page: env.Probe, prep: showProbe(fake.ProbeNotRun)}, // 未检测
	{name: "probe-running", page: env.Probe, prep: showProbe(fake.ProbeInProgress)},
	{name: "probe-one", page: env.Probe, prep: showProbe(fake.ProbeOneAddress)},
	{name: "probe-mixed-scrolled", page: env.Probe, prep: showProbe(fake.ProbeMixed, "", "")},
	{name: "probe-leak-stale", page: env.Probe, prep: showProbe(fake.ProbeLeakStale)},
	{name: "probe-leak-stale-scrolled", page: env.Probe, prep: showProbe(fake.ProbeLeakStale, "", "")},
	{name: "probe-stale", page: env.Probe, prep: showStale()},
	{name: "probe-stale-scrolled", page: env.Probe, prep: showStale("", "", "")},
	{name: "probe-leak-notice", page: env.Probe, prep: showProbe(fake.ProbeLeakNotice)},
	{name: "probe-leak-notice-scrolled", page: env.Probe, prep: showProbe(fake.ProbeLeakNotice, "", "")},
	{name: "probe-lists-pending", page: env.Probe, prep: showProbe(fake.ProbeListsPending)},
	{name: "probe-one-scrolled", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "")},
	{name: "probe-one-end", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "", "", "", "")},
	{name: "probe-one-open", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "DNS 对比")},
	{name: "probe-one-open-more", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "", "风险", "登记与路由", "")},
	{name: "probe-two", page: env.Probe, prep: showProbe(fake.ProbeTwoAddresses, "")},
	{name: "probe-failed", page: env.Probe, prep: showProbe(fake.ProbeSourcesFailed, "")},
	{name: "probe-stopped", page: env.Probe, prep: stopCore},
	{name: "probe-one-stopped", page: env.Probe, prep: probeThenStop("WebRTC")},
	{name: "probe-missing", page: env.Probe, prep: missingNode},
	{name: "probe-exits", page: env.Probe, prep: clickOnly("出口")},
	{name: "probe-evidence-exit", page: env.Probe, prep: showDetails(fake.ProbeWebExit, "", "", "Claude", "")},
	{name: "probe-evidence-netflix", page: env.Probe, prep: showDetails(fake.ProbeOneAddress, "", "", "Netflix", "")},
	{name: "probe-evidence-stale", page: env.Probe, prep: showDetails(fake.ProbeStale, "", "", "ChatGPT", "")},
}
