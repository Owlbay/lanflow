package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// netSnapshots are those of 网络.
var netSnapshots = []snapshot{
	{name: "net", page: env.Net},
	{name: "net-connectivity", page: env.Net, prep: clickOnly("连通性")},
	{name: "net-dns", page: env.Net, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("DNS 查询"))
		tt.Frame()
		click(t, tt, i18n.T("查询"))
	}},
	{name: "dialog-add-site", page: env.Net, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("连通性"))
		tt.Frame()
		click(t, tt, i18n.T("＋ 添加网站"))
	}},
	{name: "empty-net-stopped", page: env.Net, prep: stopCore},
}
