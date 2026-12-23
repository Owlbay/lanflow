package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// connsSnapshots are those of 连接.
var connsSnapshots = []snapshot{
	{name: "conns", page: env.Conns},
	{name: "conns-detail", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		// The rows come in no fixed order, and not all fit: the first one.
		for _, txt := range tt.Texts() {
			if strings.HasSuffix(txt, ":443") {
				click(t, tt, txt)
				return
			}
		}
	}},
	{name: "conns-closed", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("已关闭 %d", 0))
	}},
	{name: "conns-topology", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("拓扑"))
	}},
	{name: "conns-topology-hover", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("拓扑"))
		tt.Frame()
		if r, ok := tt.Find(i18n.T("网络拓扑")); ok {
			// Hover the middle of the first column (the device nodes).
			tt.Move(r.X+r.W*0.08, r.Y+r.H*0.5)
			tt.Frame()
		}
	}},
	{name: "empty-conns-stopped", page: env.Conns, prep: stopCore},
	{name: "empty-conns-search", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("zzzz")
	}},
}
