package rules

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// A disabled rule is written in the muted color, not faded; under increased
// contrast that is the text's.
func TestDisabledRuleMuted(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for _, contrast := range []bool{false, true} {
			f := fake.NewInstant()
			e, _ := testEnv(f)
			e.Phone, e.Mobile, e.Touch = phone, phone, phone
			var payload string
			for _, r := range f.Rules() {
				if r.CustomID == "" && r.Payload != "" {
					if err := f.SetRuleDisabled(r.Index, true); err != nil {
						t.Fatal(err)
					}
					payload = r.Payload
					break
				}
			}
			p := New(e)
			p.onlyDisabled = true
			w := 1000
			if phone {
				w = 390
			}
			tt := newTester(p, w, 800)
			tt.SetScale(3)
			tt.SetPreferences(ui.Preferences{HighContrast: contrast})
			tt.Frame()
			tt.Advance(time.Second)
			r, ok := tt.Find(payload)
			if !ok {
				t.Fatalf("no %q: %q", payload, tt.Texts())
			}
			want := env.TokensFor(false, contrast).Muted
			img, n := tt.Image(), 0
			for y := int(r.Y * 3); y < int((r.Y+r.H)*3); y++ {
				for x := int(r.X * 3); x < int((r.X+r.W)*3); x++ {
					if px := img.RGBAAt(x, y); px.R == want.R && px.G == want.G && px.B == want.B {
						n++
					}
				}
			}
			if n < 10 {
				t.Errorf("phone %v, contrast %v: %d pixels of %q in %v", phone, contrast, n, payload, want)
			}
		}
	}
}
