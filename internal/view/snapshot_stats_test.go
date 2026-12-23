package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// statsSnapshots are those of 统计.
var statsSnapshots = []snapshot{
	{name: "stats", page: env.Stats},
	{name: "stats-domain", page: env.Stats, prep: clickOnly("域名")},
	{name: "stats-process", page: env.Stats, prep: clickOnly("进程")},
	{name: "stats-rule", page: env.Stats, prep: clickSegment("规则")},
	{name: "stats-proxy", page: env.Stats, prep: clickSegment("代理|统计")},
	{name: "stats-country", page: env.Stats, prep: clickOnly("地区")},
	{name: "stats-inbound", page: env.Stats, prep: clickOnly("入站")},
	{name: "stats-today", page: env.Stats, prep: clickOnly("今天")},
	{name: "stats-empty", page: env.Stats, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.ResetTrafficStats(); err != nil {
			t.Fatal(err)
		}
	}},
}
