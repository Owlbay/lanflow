package proxies

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// TestDirectListReadable: 直连 mode leaves the list as readable as in
// 规则 mode (no dimming), and says in a banner that picking does nothing.
func TestDirectListReadable(t *testing.T) {
	const node, banner = "新加坡 02", "直连模式下节点选择不生效。"
	api := fake.NewInstant()
	e, _ := testEnv(api)
	tt := open(New(e), 1000, 600)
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

// TestChainBanner: the page says that chains do not work while they do not, with
// the first reason, and leads to the list of them.
func TestChainBanner(t *testing.T) {
	const title, why = "有链路用不了", "「甲」的一跳不见了"
	api := fake.NewInstant()
	e, _ := testEnv(api)
	tt := open(New(e), 1000, 600)
	if tt.HasText(title) {
		t.Fatalf("all of them work: %q", tt.Texts())
	}
	api.SetChainsBroken(why, "「乙」的一跳不见了")
	tt.Frame()
	if !tt.HasText(title) || !tt.HasText(why) || tt.HasText("「乙」的一跳不见了") {
		t.Fatalf("no banner with the first reason: %q", tt.Texts())
	}
	tt.Advance(time.Second) // the banner has come in
	tt.Frame()
	press(t, tt, ui.RoleButton, "查看")
	if !tt.HasText("新建链路") {
		t.Fatalf("the list did not open: %q", tt.Texts())
	}
	api.SetChainsBroken()
	for range 20 {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if tt.HasText(title) {
		t.Fatalf("the banner stays: %q", tt.Texts())
	}
}
