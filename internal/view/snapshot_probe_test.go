package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// probeSnapshots are those of 检测 in each of its states; probe_more_test.go has more.
var probeSnapshots = []snapshot{
	{name: "probe", page: env.Probe, prep: showProbe(fake.ProbeNotRun)}, // 未检测
	{name: "probe-running", page: env.Probe, prep: showProbe(fake.ProbeInProgress)},
	{name: "probe-one", page: env.Probe, prep: showProbe(fake.ProbeOneAddress)},
	{name: "probe-one-end", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "", "")},
	{name: "probe-mixed", page: env.Probe, prep: showProbe(fake.ProbeMixed)},
	{name: "probe-mixed-end", page: env.Probe, prep: showProbe(fake.ProbeMixed, "", "")},
	{name: "probe-leak-stale", page: env.Probe, prep: showProbe(fake.ProbeLeakStale)},
	{name: "probe-stale", page: env.Probe, prep: showStale()},
	{name: "probe-stale-end", page: env.Probe, prep: showStale("", "")},
	{name: "probe-leak-notice", page: env.Probe, prep: showProbe(fake.ProbeLeakNotice)},
	{name: "probe-lists-pending", page: env.Probe, prep: showProbe(fake.ProbeListsPending)},
	{name: "probe-one-open", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "DNS 对比", "网络类型", "风险")},
	{name: "probe-one-open-more", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "数据来源", "登记与路由", "")},
	{name: "probe-two", page: env.Probe, prep: showProbe(fake.ProbeTwoAddresses)},
	{name: "probe-two-end", page: env.Probe, prep: showProbe(fake.ProbeTwoAddresses, "")},
	{name: "probe-failed", page: env.Probe, prep: showProbe(fake.ProbeSourcesFailed)},
	{name: "probe-one-stopped", page: env.Probe, prep: probeThenStop("WebRTC")},
	{name: "probe-stopped", page: env.Probe, prep: stopCore},
	{name: "probe-missing", page: env.Probe, prep: missingNode},
	{name: "empty-probe-stopped", page: env.Probe, prep: stopCore},
	{name: "probe-evidence-exit", page: env.Probe, prep: showDetails(fake.ProbeWebExit, "", "Claude", "GitHub", "")},
	{name: "probe-evidence-netflix", page: env.Probe, prep: showDetails(fake.ProbeOneAddress, "", "Netflix", "Docker Hub", "")},
	{name: "probe-evidence-mixed", page: env.Probe, prep: showDetails(fake.ProbeMixed, "", "Claude", "npm", "")},
	{name: "probe-evidence-stale", page: env.Probe, prep: showDetails(fake.ProbeStale, "", "ChatGPT", "")},
}

// allChecks has everything of 检测设置 on.
var allChecks = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}

// setChecks sets what 检测 is to check, in place of the defaults.
func setChecks(t *testing.T, api *fake.Fake, checks model.ProbeSettings) {
	t.Helper()
	set := api.Settings()
	set.Language, set.Probe = i18n.Lang(), checks // saving applies the language
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
}

// showProbe shows 检测, all of it on, with the results of state for the main
// group's node and opens the lines named; each "" among them scrolls the list a screen
// on.
func showProbe(state fake.ProbeSample, lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		setChecks(t, api, allChecks)
		api.ShowProbe("东京 03", state)
		tt.Frame()
		openLines(t, tt, lines...)
	}
}

// showDetails is showProbe with the pointer out of the way: the tooltip of a
// service lies over the details above it.
func showDetails(state fake.ProbeSample, lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	show := showProbe(state, lines...)
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		show(t, api, s, tt)
		tt.Move(1, 1)
		tt.Frame()
	}
}

// showStale is showProbe with all about the exit out of date, 三轮复测 too.
func showStale(lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	show := showProbe(fake.ProbeStale, lines...)
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		api.ShowStability("东京 03", fake.StabilitySteady)
		show(t, api, s, tt)
	}
}

// openLines opens the lines named, scrolling to those out of view, and
// scrolls the list on for each "".
func openLines(t *testing.T, tt *ui.Tester, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if line == "" {
			tt.Scroll(300, 400, 0, 400)
		} else {
			for i := 0; i < 8 && tt.Click(i18n.T(line)) != nil; i++ { // out of view
				dy := float32(250)
				if i > 3 {
					dy = -250
				}
				tt.Scroll(300, 400, 0, dy)
				settlePhone(tt)
			}
		}
		for range 4 { // the details open one frame after another
			pass(tt, time.Second)
			tt.Frame()
		}
	}
}

// missingNode puts the main group on a node that the core does not list.
func missingNode(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	t.Helper()
	if err := api.SelectProxy(api.Proxies().MainGroup, "HK 99"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// probeThenStop is showProbe with one address and the core stopped after,
// then the lines opened.
func probeThenStop(lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		showProbe(fake.ProbeOneAddress)(t, api, s, tt)
		stopCore(t, api, s, tt)
		tt.Frame()
		openLines(t, tt, lines...)
	}
}
