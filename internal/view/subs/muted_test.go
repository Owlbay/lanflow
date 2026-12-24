package subs

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func inkIn(tt *ui.Tester, r ui.Rect, col ui.Color) (n int) {
	img := tt.Image()
	for y := int(r.Y * 3); y < int((r.Y+r.H)*3); y++ {
		for x := int(r.X * 3); x < int((r.X+r.W)*3); x++ {
			if px := img.RGBAAt(x, y); px.R == col.R && px.G == col.G && px.B == col.B {
				n++
			}
		}
	}
	return n
}

// In the aggregate editor a source that is off is written in the muted color,
// not faded, and the circle of a member that is not the default is in Off.
func TestAggregateOffMutedAndRadio(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := NewAggregates(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 1200, 3000)
	p.openAggregate(nil)
	d := &p.agg
	d.sources[1].yaml = nodesYAML(2)
	d.applyTemplate("lite")
	p.previewAggregate()
	d.sources[1].enabled = false
	tt.SetScale(3)
	tt.Frame()
	tt.Frame()
	k := env.TokensFor(false, false)
	r, ok := tt.Find("已停用")
	if !ok {
		t.Fatalf("no 已停用: %q", tt.Texts())
	}
	title := sourceTitle(&d.sources[1], 1)
	at, ok := tt.Find(title)
	if !ok {
		t.Fatalf("no %q by %v: %q", title, r, tt.Texts())
	}
	if n := inkIn(tt, at, k.Muted); n < 5 {
		t.Errorf("%d pixels of %q are muted", n, title)
	}

	a, ok := tt.Access("🚀 节点选择")
	if !ok {
		t.Fatal("no group")
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	tt.Advance(time.Second)
	tt.Frame()
	radio := access(t, tt, ui.RoleRadio, "设为默认：直连", 0)
	b := radio.Bounds
	if n := inkIn(tt, ui.Rect{X: b.X + 8, Y: b.Y + b.H/2 - 6, W: 12, H: 12}, k.Off); n < 8 {
		t.Errorf("%d pixels of the circle are in Off", n)
	}
}

// A node that is hidden and a member taken out of its group turn muted.
func TestAggregateHiddenAndRemovedMuted(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := NewAggregates(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 1200, 3000)
	p.openAggregate(nil)
	d := &p.agg
	d.sources[1].yaml = nodesYAML(2)
	d.applyTemplate("lite")
	p.previewAggregate()
	tt.SetScale(3)
	tt.Frame()
	tt.Frame()
	k := env.TokensFor(false, false)
	click := func(r ui.Rect) {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(time.Second)
		tt.Frame()
	}

	group, ok := tt.Access("🚀 节点选择")
	if !ok {
		t.Fatal("no group")
	}
	click(group.Bounds)
	member := func() int {
		return inkIn(tt, access(t, tt, ui.RoleRadio, "设为默认：直连", 0).Bounds, k.Muted)
	}
	before := member()
	click(access(t, tt, ui.RoleButton, "移出 直连", 0).Bounds)
	if after := member(); after < before+20 {
		t.Errorf("removed member: %d muted pixels, %d before", after, before)
	}

	// The nodes are in the advanced mode's section.
	if err := tt.Click("高级模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// What is left of the eye on a node's row holds its name.
	node := func(label string) ui.Rect {
		b := access(t, tt, ui.RoleButton, label, 0).Bounds
		return ui.Rect{X: b.X - 520, Y: b.Y, W: 440, H: b.H}
	}
	before = inkIn(tt, node("隐藏节点"), k.Muted)
	click(access(t, tt, ui.RoleButton, "隐藏节点", 0).Bounds)
	if after := inkIn(tt, node("显示节点"), k.Muted); after < before+20 {
		t.Errorf("hidden node: %d muted pixels, %d before", after, before)
	}
}

// On the phone too the title of a source that is off is muted.
func TestPhoneSourceOffTitle(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(env.FormPhone)
	p := NewAggregates(e)
	tt := ui.NewTester(envtest.Themed(env.FormPhone, p.View), 390, 2000)
	p.openAggregate(nil)
	d := &p.agg
	d.sources[1].yaml = nodesYAML(2)
	d.sources[1].enabled = false
	tt.SetScale(3)
	tt.Frame()
	tt.Frame()
	const title = "YAML 配置 #2"
	r, ok := tt.Find(title)
	if !ok {
		t.Fatalf("no %q: %q", title, tt.Texts())
	}
	if n := inkIn(tt, r, env.TokensFor(false, false).Muted); n < 5 {
		t.Errorf("%d pixels of %q are muted", n, title)
	}
}
