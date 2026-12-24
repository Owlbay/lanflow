package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// phoneConnsSnapshots are 连接's frames (phoneSnapshots).
var phoneConnsSnapshots = []snapshot{
	// 活动's segments.
	{name: "conns", page: env.Conns},
	{name: "conns-detail", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		for _, txt := range tt.Texts() {
			if strings.HasSuffix(txt, ":443") {
				if r, ok := tt.Find(txt); ok {
					tapAt(tt, r)
				}
				return
			}
		}
	}},
}
