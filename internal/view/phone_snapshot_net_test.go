package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneNetSnapshots are 网络's frames (phoneSnapshots).
var phoneNetSnapshots = []snapshot{
	{name: "net", page: env.Net},
	{name: "net-connectivity", page: env.Net, prep: clickOnly("连通性")},
	{name: "net-dns", page: env.Net, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("DNS 查询"))
		tt.Frame()
		click(t, tt, i18n.T("查询"))
	}},
	{name: "net-scrolled", page: env.Net, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 600)
	}},
}
