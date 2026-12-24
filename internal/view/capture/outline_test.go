package capture

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// Under increased contrast the chosen row of the table has an outline.
func TestSelectedRowOutline(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	line := env.TokensFor(false, true).Outline
	// The pixels of the outline left of where the detail opens.
	count := func() (n int) {
		img := tt.Image()
		for y := range 800 {
			for x := range 600 {
				if px := img.RGBAAt(x, y); px.R == line.R && px.G == line.G && px.B == line.B {
					n++
				}
			}
		}
		return n
	}
	before := count()
	p.sel = 3
	tt.Frame()
	tt.Frame()
	if after := count(); after < before+600 {
		t.Errorf("%d outline pixels with a row chosen, %d without", after, before)
	}
}
