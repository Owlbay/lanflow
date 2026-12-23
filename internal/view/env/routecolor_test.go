package env_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestRouteColorsUnused: after the last color, a node gets one that nothing
// on the page has: with the main exit not on it, five nodes differ. What an
// exit has does not depend on the nodes.
func TestRouteColorsUnused(t *testing.T) {
	var th ui.Theme
	frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) { th = *c.Theme() })
	exits := []model.ExitRoute{{Node: "主", Main: true}, {Node: "甲"}, {Node: "乙"}}
	for _, nodes := range [][]string{
		{"A", "B", "C", "D", "E"},
		{"甲", "A", "B", "C", "D"},
		{"A", "乙", "B", "DIRECT", "C", "D"},
	} {
		got := env.RouteColorsFor(&th, exits, nodes...)
		had := map[ui.Color]string{}
		for _, node := range nodes {
			if other, ok := had[got[node]]; ok {
				t.Errorf("%q: %s and %s are both %v", nodes, other, node, got[node])
			}
			had[got[node]] = node
		}
		alone := env.RouteColorsFor(&th, exits)
		for _, x := range exits {
			if got[x.Node] != alone[x.Node] {
				t.Errorf("%q: %s is %v, without them %v", nodes, x.Node, got[x.Node], alone[x.Node])
			}
		}
	}
}
