package capture

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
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

// TestResultGivesRoomToPaths: on a tablet held upright 结果 takes no more than
// the rows listed need, whole, and 请求 has the rest; the column does not get
// wider and narrower with them. One on its side, and a computer, stay as they
// were.
func TestResultGivesRoomToPaths(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	usual := func(cols []ui.TableColumn) float32 {
		return cols[slices.IndexFunc(cols, func(col ui.TableColumn) bool { return col.ID == "result" })].Width
	}
	short := []model.CaptureFlow{{Method: "GET", Status: 200}, {Method: "POST", Status: 404}}
	long := []model.CaptureFlow{{Method: "OPTIONS", Status: 200}}
	for _, tc := range []struct {
		form   env.Form
		room   float32
		narrow bool
	}{{env.FormTablet, 668, true}, {env.FormTablet, 592, true}, {env.FormTablet, 902, false}, {env.FormDesktop, 592, false}} {
		p := New(e)
		ui.NewTester(envtest.Themed(tc.form, func(c *ui.Context) {
			width := func(rows []model.CaptureFlow) float32 {
				return usual(p.narrowResult(c, p.fitColumns(c, tc.room), rows, tc.room))
			}
			was, first, wide, again := usual(p.fitColumns(c, tc.room)), width(short), width(long), width(short)
			if !tc.narrow {
				if first != was || wide != was {
					t.Errorf("form %d, room %v: 结果 is %v, then %v, not %v", tc.form, tc.room, first, wide, was)
				}
				return
			}
			need := resultWidth(c, long[0]) + 2*c.Theme().Space(2.5)
			if first >= was-20 || wide < need || again != wide {
				t.Errorf("form %d, room %v: 结果 is %v for short methods, %v for one that needs %v, then %v; was %v", tc.form, tc.room, first, wide, need, again, was)
			}
			p.resultRoom, p.resultFor = 0, nil // as another frame of the tester starts
		}), 1000, 600)
	}
}

// TestSizeGivesRoomToPaths: on a tablet held upright 大小 leaves where 请求 is
// too narrow for its paths with 结果 narrowed; one on its side keeps all.
func TestSizeGivesRoomToPaths(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	rows := []model.CaptureFlow{{Method: "POST", Status: 200}}
	for _, tc := range []struct {
		form env.Form
		room float32
		want []string
	}{
		{env.FormTablet, 668, []string{"time", "process", "result", "host", "more"}}, // 820 wide
		{env.FormTablet, 592, []string{"time", "process", "result", "host", "more"}}, // 744 wide
		{env.FormTablet, 902, []string{"time", "process", "result", "host", "size", "dur", "more"}},
		{env.FormDesktop, 668, []string{"time", "process", "result", "host", "size", "more"}},
	} {
		p := New(e)
		ui.NewTester(envtest.Themed(tc.form, func(c *ui.Context) {
			var got []string
			cols := p.narrowResult(c, p.fitColumns(c, tc.room), rows, tc.room)
			for _, col := range cols {
				got = append(got, col.ID)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("form %d, room %v: columns %q, want %q", tc.form, tc.room, got, tc.want)
			}
			if w := p.hostWidth(cols, tc.room); tc.form == env.FormTablet && tc.room > 600 && w < 270 {
				t.Errorf("form %d, room %v: 请求 is %v wide", tc.form, tc.room, w)
			}
		}), 1000, 600)
	}
}

// TestPathWholeOrTelling: a path is not shown where fewer than two letters
// would be left at an end; a short one is where all of it fits.
func TestPathWholeOrTelling(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	p := New(e)
	const host, path = "login.example.com", "/oauth/token"
	ui.NewTester(envtest.Themed(env.FormTablet, func(c *ui.Context) {
		size, weight := env.TextStyle(c, env.TextBodyStrong)
		beside := colwidth.Weighted(c, "", size, weight, 0, host) + 8
		size, weight = env.TextStyle(c, env.TextCaption)
		cut := beside + colwidth.Weighted(c, "", size, weight, 0, "/oa…en")
		for _, tc := range []struct {
			path string
			room float32
			want bool
		}{{path, cut, true}, {path, cut - 1, false}, {"/v1", cut - 1, true}, {"/v1", beside, false}} {
			p.hostRoom = tc.room
			if got := p.pathFits(c, host, tc.path); got != tc.want {
				t.Errorf("%q in %v beside a host that takes %v: shown %v", tc.path, tc.room, beside, got)
			}
		}
	}), 1000, 600)
}
