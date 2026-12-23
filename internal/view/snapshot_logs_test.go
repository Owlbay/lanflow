package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// logsSnapshots are those of 日志.
var logsSnapshots = []snapshot{
	{name: "logs", page: env.Logs},
	{name: "empty-logs-cleared", page: env.Logs, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.ClearLogs() }},
}
