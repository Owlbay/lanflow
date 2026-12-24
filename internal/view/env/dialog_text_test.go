package env_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestDialogTexts: a dialog's error and its long texts are twice as large where
// the system asks for that, on every form.
func TestDialogTexts(t *testing.T) {
	const pad = 8 // LongText's, above and below
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		heights := func(scale float32) (out [3]float32) {
			tt := frame(form, false, ui.Preferences{TextScale: scale}, func(c *ui.Context) {
				var shown string
				open := true
				env.Dialog(c, &open, env.DialogOptions{Title: "对话框"}, func() {
					env.DialogError(c, "出错", &shown)
					env.LongText(c, "说明", false)
					env.LongText(c, "详情", true)
				}, nil)
			})
			tt.SetSize(900, 900)
			tt.Frame()
			tt.Advance(time.Second) // it is in place
			tt.Frame()
			for i, s := range []string{"出错", "说明", "详情"} {
				b, ok := tt.Find(s)
				if !ok {
					t.Fatalf("no %q: %q", s, tt.Texts())
				}
				out[i] = b.H
			}
			out[1], out[2] = out[1]-2*pad, out[2]-2*pad
			return out
		}
		one, two := heights(1), heights(2)
		for i, name := range []string{"DialogError", "LongText", "LongText mono"} {
			if r := two[i] / one[i]; r < 1.9 || r > 2.1 {
				t.Errorf("form %d: %s is %v high, and %v with text twice as large", form, name, one[i], two[i])
			}
		}
	}
}
