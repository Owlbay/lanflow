package view

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
)

// TestTrayMeasuredCountry: the flags of the tray panel are those of the page
// 代理: of where a node's exit was measured, else of what its name says.
func TestTrayMeasuredCountry(t *testing.T) {
	const node = "东京 03"
	open := func(cc string) (*trayPanel, *ui.Tester) {
		_, p, tt, _ := newTrayCalls(t, func(_ *testing.T, a *trayAPI) {
			a.proxies = func(px *model.ProxySnapshot) {
				pr := px.Proxies[node]
				pr.ExitCountry = cc
				px.Proxies[node] = pr
				px.Groups[0].Now = node
			}
		})
		return p, tt
	}
	for cc, want := range map[string]string{"": "JP", "HK": "HK"} {
		p, _ := open(cc)
		px := p.h.hostAPI().Proxies()
		if got := trayCountry(node, node, px.Proxies[node], false); got != want {
			t.Errorf("measured in %q: the head has %q, want %q", cc, got, want)
		}
		found := false
		for _, r := range nodeRows(px.Groups[0], trayGroups{ProxySnapshot: px}, "") {
			if r.id == node {
				found = true
				if r.code != want {
					t.Errorf("measured in %q: the row has %q, want %q", cc, r.code, want)
				}
			}
		}
		if !found {
			t.Fatal("no row of the node")
		}
	}
	// Both are drawn: the flag in the head and the one in the row.
	_, named := open("")
	_, measured := open("HK")
	list := trayListAt(t, named)
	size := named.Image().Bounds()
	for part, r := range map[string]image.Rectangle{
		"head": image.Rect(0, 0, size.Max.X, 90),
		"list": image.Rect(0, int(list.Y), size.Max.X, int(list.Y+list.H)),
	} {
		if !differs(named.Image(), measured.Image(), r) {
			t.Errorf("the flag in the %s stays that of the name", part)
		}
	}
}

func differs(a, b image.Image, in image.Rectangle) bool {
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				return true
			}
		}
	}
	return false
}
