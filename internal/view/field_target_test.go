package view

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestFieldRowsMeasured: smallTargets measures what makes up one field's row as
// one, and nothing else.
func TestFieldRowsMeasured(t *testing.T) {
	text := func(c *ui.Context) ui.Element {
		return ui.TextInput(c, new(string)).Padding(0).Border(0, ui.Transparent)
	}
	// side is a box beside or under a field that takes a tap for it.
	side := func(c *ui.Context, key string, w, h float32) {
		b := ui.Box(c.Key(key)).Size(w, h).Shrink(0).Cursor(ui.CursorText)
		b.Clicked()
	}
	// row is a label over a field, between two sides.
	row := func(c *ui.Context, name string, label, field, sides float32) {
		ui.Row(c.Key(name)).Label(name).Children(func() {
			side(c, "left", 16, sides)
			ui.Column(c).Width(200).Children(func() {
				var l ui.Element
				if label > 0 {
					l = ui.Text(c, name).Height(label).FontSize(8)
				}
				in := text(c).Height(field).Label(name)
				if label > 0 {
					in.LabelledBy(l)
				}
			})
			side(c, "right", 16, sides)
		})
	}
	for _, tc := range []struct {
		name string
		view func(c *ui.Context)
		want int // how many are too small
	}{
		{"whole", func(c *ui.Context) { row(c, "a", 30, 34, 64) }, 0},
		{"field too small", func(c *ui.Context) { row(c, "a", 0, 20, 20) }, 3},
		{"sides without a row", func(c *ui.Context) { row(c, "a", 0, 20, 64) }, 3},
		// 34 high each: together they would do.
		{"two rows", func(c *ui.Context) { row(c, "a", 14, 20, 34); row(c, "b", 14, 20, 34) }, 8},
		{"button in the row", func(c *ui.Context) {
			ui.Row(c).Children(func() {
				row(c, "a", 30, 34, 64)
				ui.ButtonBase(c.Key("paste")).Size(30, 30)
			})
		}, 1},
		// Text with the pointer of a field, apart from any: not a part of one.
		{"beside two fields", func(c *ui.Context) {
			text(c).Size(200, 44)
			side(c, "stray", 200, 20)
			text(c.Key("second")).Size(200, 44)
		}, 1},
	} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).AlignItems(ui.Start).Children(func() { tc.view(c) })
		}, 500, 600)
		if got := smallTargets(layoutOf(tt)); len(got) != tc.want {
			t.Errorf("%s: %d too small, want %d: %q", tc.name, len(got), tc.want, got)
		}
	}
}

// TestFieldRowTap: what is measured as one field's row is one indeed, by taps
// at its corners, in its label and at its bottom.
func TestFieldRowTap(t *testing.T) {
	for _, form := range []env.Form{env.FormTablet, env.FormPhone} {
		for _, why := range []string{"", "不对"} {
			one, two := "", "not-empty"
			fail := ""
			tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
				ui.Column(c).Padding(10).Children(func() {
					env.RowGroup(c, func() {
						env.RowInput(c, &one, env.RowInputOptions{Label: "问题描述", Lines: 4})
						env.RowInput(c, &two, env.RowInputOptions{Label: "联系方式", Err: fail, Button: &env.Btn{Label: "粘贴"}})
						env.RowInput(c, new(string), env.RowInputOptions{Label: "端口"})
					})
				})
			}), 390, 700)
			fail = why // which shows under a field that has a value
			tt.Frame()
			tt.Frame()
			page := layoutOf(tt)
			if got := smallTargets(page); len(got) > 0 && !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "粘贴") }) {
				t.Errorf("form %v: too small: %q", form, got)
			}
			var fields []*laidOut
			for _, e := range page {
				if e.field {
					fields = append(fields, e)
				}
			}
			if len(fields) != 3 {
				t.Fatalf("%d fields", len(fields))
			}
			names := []string{"问题描述", "联系方式", "端口"}
			focused := func() (name string) {
				for _, n := range names {
					if a, ok := tt.AccessByRole(ui.RoleTextField, n); ok && a.Focused {
						name += n
					}
				}
				return name
			}
			for i, f := range fields {
				parts := fieldParts(page, f)
				if len(parts) < 4 { // the field, its label and what is around them
					t.Errorf("form %v %s: %d parts", form, names[i], len(parts))
				}
				// The row is all from the one end of its parts to the other.
				row := parts[0].box
				for _, p := range parts[1:] {
					x, y := min(row.X, p.box.X), min(row.Y, p.box.Y)
					row = ui.Rect{X: x, Y: y, W: max(row.X+row.W, p.box.X+p.box.W) - x, H: max(row.Y+row.H, p.box.Y+p.box.H) - y}
				}
				if i == 1 { // whose end is its button's, not the field's
					paste, ok := tt.AccessByRole(ui.RoleButton, "粘贴")
					if !ok {
						t.Fatal("no 粘贴")
					}
					row.W = paste.Bounds.X - row.X
				}
				for _, p := range append(parts, &laidOut{label: "the row", box: row}) {
					b := p.box
					// In from its corners, past the round ones of the block; the
					// middle of its bottom is its very edge where the block's is
					// straight.
					dx, dy, low := min(8, b.W/2), min(8, b.H/2), float32(1)
					if b.W < 64 {
						low = dy
					}
					for _, at := range [][2]float32{
						{b.X + dx, b.Y + dy}, {b.X + b.W - dx, b.Y + dy}, {b.X + dx, b.Y + b.H - dy},
						{b.X + b.W - dx, b.Y + b.H - dy}, {b.X + b.W/2, b.Y + b.H - low},
					} {
						other := fields[(i+1)%3].box
						tt.ClickAt(other.X+other.W/2, other.Y+other.H-4)
						tt.Frame()
						tt.ClickAt(at[0], at[1])
						tt.Frame()
						if got := focused(); got != names[i] {
							t.Errorf("form %v %q: a tap at %v of %v goes to %q, want %s", form, why, at, p, got, names[i])
						}
					}
				}
			}
		}
	}
}
