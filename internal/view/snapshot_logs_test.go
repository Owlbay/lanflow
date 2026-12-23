package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// logsSnapshots are those of 日志.
var logsSnapshots = []snapshot{
	{name: "logs", page: env.Logs},
	{name: "empty-logs-cleared", page: env.Logs, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.ClearLogs() }},
	{name: "empty-logs-stopped", page: env.Logs, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.StopCore(); err != nil {
			t.Fatal(err)
		}
		api.ClearLogs()
	}},
	{name: "logs-paused", page: env.Logs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("暂停"))
	}},
	{name: "logs-menu", page: env.Logs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("更多"))
	}},
	{name: "logs-cleared-undo", page: env.Logs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("更多"))
		click(t, tt, i18n.T("清空"))
	}},
}
