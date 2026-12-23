package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneOverviewSnapshots are 概览's frames (phoneSnapshots).
var phoneOverviewSnapshots = []snapshot{
	// Connected, not connected, connecting, an error, first run.
	{name: "home", page: env.Overview},
	{name: "home-stopped", page: env.Overview, prep: stopCore},
	{name: "home-connecting", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		setCore(s, model.CoreStarting, "")
	}},
	{name: "home-error", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		setCore(s, model.CoreError, "start mihomo: permission denied")
	}},
	{name: "home-first-run", page: env.Overview, prep: snapFirstRun},
	{name: "home-scrolled", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 300)
		tt.Advance(time.Second)
		tt.Frame()
	}},
}
