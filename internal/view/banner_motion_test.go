package view

import (
	"testing"
	"time"

	"lanflow/internal/model"
)

// TestBannerMovesPage: a banner that comes into a page, or leaves it, moves
// what is under it along rather than making it jump.
func TestBannerMovesPage(t *testing.T) {
	api, _, tt := newTest(t)
	click(t, tt, "代理")
	pass(tt, time.Second)
	under := func() float32 {
		r, ok := tt.Find("节点选择")
		if !ok {
			t.Fatalf("no group: %q", tt.Texts())
		}
		return r.Y
	}
	for _, m := range []model.Mode{model.ModeDirect, model.ModeRule} {
		from := under()
		if err := api.SetMode(m); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		pass(tt, 48*time.Millisecond)
		mid := under()
		pass(tt, time.Second)
		if to := under(); mid == from || mid == to || (mid-from)*(to-mid) < 0 {
			t.Errorf("%s: what is under the banner goes %v, %v, %v", m, from, mid, to)
		}
	}
}
