package rules

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// Under increased contrast the chosen row of the table has an outline.
func TestSelectedRowOutline(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := newTester(p, 1100, 800)
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	line := env.TokensFor(false, true).Outline
	count := func() (n int) {
		img := tt.Image()
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] == line.R && img.Pix[i+1] == line.G && img.Pix[i+2] == line.B {
				n++
			}
		}
		return n
	}
	before := count()
	p.selectedRow = 0
	tt.Frame()
	tt.Frame()
	if after := count(); after < before+600 {
		t.Errorf("%d outline pixels with a row chosen, %d without", after, before)
	}
}
