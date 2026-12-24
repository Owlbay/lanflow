package capture

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// A picture lies on a ground of its own, with a line around.
func TestImageGround(t *testing.T) {
	pv := &bodyPreview{src: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 40, 40)))} // all transparent
	var k *env.TokenSet
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		k = env.Tokens(c)
		ui.Row(c).Padding(10).AlignItems(ui.Start).Children(func() { (&Page{}).image(c, pv) })
	}), 100, 80)
	tt.Frame()
	img := tt.Image()
	for _, at := range []struct {
		name string
		x, y int
		want ui.Color
	}{{"middle", 30, 30, k.ImageGround}, {"edge", 10, 30, k.Line}} {
		if px := img.RGBAAt(at.x, at.y); px.R != at.want.R || px.G != at.want.G || px.B != at.want.B {
			t.Errorf("%s is %v, want %v", at.name, px, at.want)
		}
	}
}
