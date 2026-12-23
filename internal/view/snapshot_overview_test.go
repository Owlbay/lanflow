package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// overviewSnapshots are those of 概览.
var overviewSnapshots = []snapshot{
	{name: "overview", page: env.Overview},
	// Two rule groups through one node: one arc, one list entry.
	{name: "overview-merged", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SelectProxy("流媒体", "东京 03"); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "empty-overview-stopped", page: env.Overview, prep: stopCore},
	{name: "empty-overview-first-run", page: env.Overview, prep: snapFirstRun},
	{name: "mode-direct-overview", page: env.Overview, prep: setMode(model.ModeDirect)},
	{name: "mode-global-overview", page: env.Overview, prep: setMode(model.ModeGlobal)},
}
