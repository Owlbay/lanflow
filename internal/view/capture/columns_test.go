package capture

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestColumnsLeaveInTurn: as the table narrows, 耗时 goes first, then 大小, 时间
// and 程序, whether the window is narrow or the detail takes the room; 结果 and
// 请求 stay.
func TestColumnsLeaveInTurn(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		arg := ""
		e, _ := testEnv(fake.NewInstant(), &arg)
		p := New(e)
		var gone []string
		ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
			gone = nil
			for room := float32(1000); room >= 300; room-- {
				shown := p.fitColumns(c, room)
				for _, col := range columns {
					if !slices.Contains(gone, col.ID) && !slices.ContainsFunc(shown, func(s ui.TableColumn) bool { return s.ID == col.ID }) {
						gone = append(gone, col.ID)
					}
				}
				if len(shown)+len(gone) != len(columns) {
					t.Errorf("form %d, room %v: a column is back: %d shown, %q left out before", form, room, len(shown), gone)
				}
			}
		}), 1000, 600)
		if want := []string{"dur", "size", "time", "process"}; !slices.Equal(gone, want) {
			t.Errorf("form %d: left out in the order %q, want %q", form, gone, want)
		}
	}
}
