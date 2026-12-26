package env_test

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// A control that copies shows a tick for a moment, in the same width, and says
// 「已复制」 to assistive tools alone.
func TestCopyControlsTick(t *testing.T) {
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		ui.Column(c).AlignItems(ui.Start).Children(func() {
			env.CopyButton(c, "button", env.Btn{Kind: env.Secondary, Label: "复制命令"}, func() string { return "a command" })
			env.CopyRow(c, "row", "复制链接", func() string { return "a link" })
		})
	}), 400, 300)
	for _, x := range []struct{ name, copied string }{{"复制命令", "a command"}, {"复制链接", "a link"}} {
		tt.Move(399, 299) // away from both, which hover would repaint
		tt.Advance(2 * time.Second)
		tt.Frame()
		before, ok := tt.AccessByRole(ui.RoleButton, x.name)
		if !ok {
			t.Fatalf("no %s: %q", x.name, tt.Texts())
		}
		b := before.Bounds
		look := func() []byte {
			m := tt.Image()
			r := image.Rect(int(b.X), int(b.Y), int(b.X+b.W), int(b.Y+b.H))
			var out []byte
			for y := r.Min.Y; y < r.Max.Y; y++ {
				out = append(out, m.Pix[m.PixOffset(r.Min.X, y):m.PixOffset(r.Max.X, y)]...)
			}
			return out
		}
		was := look()
		tt.Announcements()
		if err := tt.Click(x.name); err != nil {
			t.Fatal(err)
		}
		tt.Move(399, 299)
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		after, ok := tt.AccessByRole(ui.RoleButton, x.name)
		if !ok || tt.Clipboard() != x.copied || after.Bounds.W != b.W {
			t.Errorf("%s: there %v, clipboard %q, width %v then %v", x.name, ok, tt.Clipboard(), b.W, after.Bounds.W)
		}
		if said := tt.Announcements(); !slices.Contains(said, "已复制") {
			t.Errorf("%s: announced %q", x.name, said)
		}
		if slices.Equal(look(), was) {
			t.Errorf("%s: no tick", x.name)
		}
		tt.Advance(2 * time.Second)
		tt.Frame()
		if !slices.Equal(look(), was) {
			t.Errorf("%s: the tick stays", x.name)
		}
	}
}
