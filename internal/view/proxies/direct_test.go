package proxies

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// TestDirectListReadable: 直连 mode leaves the list as readable as in
// 规则 mode (no dimming), and says in a banner that picking does nothing.
func TestDirectListReadable(t *testing.T) {
	const node, banner = "新加坡 02", "当前为直连模式，节点选择不生效。"
	api := fake.NewInstant()
	_ = api.SaveUIState(model.UIState{OpenGroups: map[string]bool{"节点选择": true}})
	e, _ := testEnv(api)
	tt := ui.NewTester(New(e).View, 800, 600)
	// darkest is the darkest value of the node's name, the text's own
	// color where it is drawn opaque.
	darkest := func() uint32 {
		r, ok := tt.Find(node)
		if !ok {
			t.Fatalf("no node %q: %q", node, tt.Texts())
		}
		img := tt.Image()
		low := uint32(0xffff)
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				cr, cg, cb, _ := img.At(x, y).RGBA()
				low = min(low, (cr+cg+cb)/3)
			}
		}
		return low
	}
	want := darkest()
	if err := api.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(banner) {
		t.Fatalf("no banner: %q", tt.Texts())
	}
	// Half a step of tolerance for where the glyphs land after the banner
	// moves them down; dimmed to 60% they are some 100 steps lighter.
	if got := darkest(); got > want+0x0800 {
		t.Errorf("node name is dimmed: darkest %#x, in 规则 mode %#x", got, want)
	}
}
