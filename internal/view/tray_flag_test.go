package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestTrayFlags: the menu and what is told beside the icon have no flag the
// system draws a crossed box for (env.Shown), wherever a name comes in. Where
// it draws them all there is nothing to leave out.
func TestTrayFlags(t *testing.T) {
	const node, sub = "🇹🇼 台湾 01", "🇹🇼 机场"
	api := fake.NewInstant()
	var told string
	tr := &tray{h: &flashHost{testTrayHost: testTrayHost{api}, onMac: true}, setText: func(s string) { told = s },
		later: func(time.Duration, func()) {}}
	main := model.ProxyGroup{Name: "节点选择", Type: model.GroupSelect, Now: node, All: []string{node}}
	auto := model.ProxyGroup{Name: "自动选择", Type: model.GroupURLTest, Now: node, Fixed: node, All: []string{node}}
	px := model.ProxySnapshot{MainGroup: main.Name, Groups: []model.ProxyGroup{main, auto},
		Proxies: map[string]model.Proxy{node: {Name: node}}}
	st := api.Status()
	menu := tr.build(st, px, []model.Subscription{{ID: "a", Name: sub, Current: true}}, main, true, "", nil)

	named := 0
	var walk func([]*mygo.MenuItem)
	walk = func(items []*mygo.MenuItem) {
		for _, it := range items {
			if it == nil {
				continue
			}
			if strings.Contains(it.Label, "台湾 01") || strings.Contains(it.Label, "机场") {
				named++
			}
			if want := env.Shown(it.Label); it.Label != want {
				t.Errorf("%q in the menu, want %q", it.Label, want)
			}
			walk(it.Submenu)
		}
	}
	walk(menu.Items())
	// The main group with its node, the subscription and its choice, all groups
	// with theirs and the one to let go of.
	if named < 8 {
		t.Errorf("only %d items have a name: the test looks at the wrong menu", named)
	}

	tr.Flash("已切换到 " + node)
	if want := env.Shown("已切换到 " + node); told != want {
		t.Errorf("told %q beside the icon, want %q", told, want)
	}
}
