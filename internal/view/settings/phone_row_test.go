package settings

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestInfoRowLabel: a value too long for its row is cut, never the label.
func TestInfoRowLabel(t *testing.T) {
	const label = "内核版本"
	value := strings.Repeat("v1.19.33-alpha-", 6)
	var full float32
	tt := ui.NewTester(func(c *ui.Context) {
		size, weight := env.TextStyle(c, env.TextBodyStrong)
		full, _ = c.MeasureText(0, ui.Span{Text: label, Size: size, Weight: weight})
		infoRow(c, label, "", value)
	}, 358, 200)
	tt.Frame()
	name, ok1 := tt.AccessByRole(ui.RoleText, label)
	val, ok2 := tt.AccessByRole(ui.RoleText, value)
	if !ok1 || !ok2 {
		t.Fatalf("the row has %q", tt.Texts())
	}
	if name.Bounds.W < full {
		t.Errorf("the label is %v wide, want %v", name.Bounds.W, full)
	}
	// The row's paddings and its gap are all that is left over.
	if used := name.Bounds.W + val.Bounds.W + 12 + 36; used < 357 || val.Bounds.X+val.Bounds.W > 342.5 {
		t.Errorf("the label %+v and the value %+v do not fill the row", name.Bounds, val.Bounds)
	}
}
