package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneStatsSnapshots are 统计's frames (phoneSnapshots).
var phoneStatsSnapshots = []snapshot{
	{name: "stats", page: env.Stats},
	{name: "stats-bar", page: env.Stats, prep: chosenBar("今天", "流量")},
	{name: "stats-bar-today", page: env.Stats, prep: chosenBar("本月|短", "最近 30 天")},
	{name: "stats-domain", page: env.Stats, prep: clickOnly("域名")},
	{name: "stats-process", page: env.Stats, prep: clickOnly("进程")},
	{name: "stats-proxy", page: env.Stats, prep: clickStrip("统计维度", "出口")},
	{name: "stats-scrolled", page: env.Stats, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 600)
	}},
	{name: "stats-empty", page: env.Stats, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.ResetTrafficStats(); err != nil {
			t.Fatal(err)
		}
	}},
}

// chosenBar chooses a range, then keeps the last bar with traffic of the
// chart titled so.
func chosenBar(rng, title string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T(rng))
		tt.Frame()
		plot, ok := tt.AccessByRole(ui.RoleGroup, i18n.T(title))
		if !ok {
			t.Fatalf("no chart: %q", tt.Texts())
		}
		b := plot.Bounds
		x := b.X + b.W - 2
		if title == "流量" { // the hours to come have none
			x = b.X + b.W*10.5/24
		}
		tapAt(tt, ui.Rect{X: x - 1, Y: b.Y, W: 2, H: b.H})
	}
}
