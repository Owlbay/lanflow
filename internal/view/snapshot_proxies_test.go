package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// proxiesSnapshots are those of 代理.
var proxiesSnapshots = []snapshot{
	{name: "proxies", page: env.Proxies},
	{name: "empty-proxies-stopped", page: env.Proxies, prep: stopCore},
	{name: "empty-proxies-first-run", page: env.Proxies, prep: snapFirstRun},
	{name: "empty-proxies-search", page: env.Proxies, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("zzzz")
	}},
	{name: "mode-direct-proxies", page: env.Proxies, prep: setMode(model.ModeDirect)},
}
