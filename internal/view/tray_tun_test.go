package view

import (
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/app/fake"
)

// TestTrayMenuTUNChanging: while TUN is on its way, whoever asked for that,
// the menu of the tray has nothing to choose there, as during a start of the
// core; the menu is made again when that begins and ends.
func TestTrayMenuTUNChanging(t *testing.T) {
	api := &serviceTUN{Fake: fake.NewInstant()}
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	tr := &tray{h: testTrayHost{api: api}}
	item := func() *mygo.MenuItem {
		t.Helper()
		tr.refreshMenu(false)
		tr.mu.Lock()
		defer tr.mu.Unlock()
		for _, it := range tr.menu.Items() {
			if it.ID == "tun" {
				return it
			}
		}
		t.Fatal("no TUN 模式 in the menu")
		return nil
	}
	for _, changing := range []string{"", "on", "", "off", ""} {
		api.mu.Lock()
		api.changing = changing
		api.mu.Unlock()
		if it := item(); it.Disabled != (changing != "") {
			t.Errorf("TUNChanging %q: disabled %v", changing, it.Disabled)
		}
	}
}
