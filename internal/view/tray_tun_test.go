package view

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env/envtest"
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

// TestTrayWhileHelperAsked: while the user is at the prompt for TUN's helper,
// in whatever window, the menu of the tray has nothing to choose there either,
// and what still asks for TUN neither switches it nor opens the window.
func TestTrayWhileHelperAsked(t *testing.T) {
	f := fake.NewInstant()
	if err := f.StartCore(); err != nil {
		t.Fatal(err)
	}
	api := envtest.PermsOver(f)
	api.SetPermission(perm.Helper, perm.NotAsked, false)
	opened := 0
	b := NewBackground(api, BackgroundOptions{ShowWindow: func(string) { opened++ }})
	tr := &tray{h: testTrayHost{api: api}}
	disabled := func() bool {
		t.Helper()
		tr.changed(app.TopicPerms)
		tr.mu.Lock()
		defer tr.mu.Unlock()
		for _, it := range tr.menu.Items() {
			if it.ID == "tun" {
				return it.Disabled
			}
		}
		t.Fatal("no TUN 模式 in the menu")
		return false
	}
	for i, asked := range []bool{false, true, false} {
		api.SetWaiting(perm.Helper, asked)
		if got := disabled(); got != asked {
			t.Errorf("asked %v: disabled %v", asked, got)
		}
		opened = 0
		b.setTUN(true)
		if (opened == 0) != asked {
			t.Errorf("%d: asked %v, opened the window %d times", i, asked, opened)
		}
	}
}

// TestTrayCheckStaysAsItIs: a click on a checkbox of the menu turns the check
// over before anything has happened. When the user cancels, or it fails, the
// menu opens the next time as it was, and the same click asks for the same.
func TestTrayCheckStaysAsItIs(t *testing.T) {
	f := fake.NewInstant()
	if err := f.StartCore(); err != nil {
		t.Fatal(err)
	}
	set := f.Settings()
	set.CaptureEnabled = true
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	decrypt(t, f) // the menu has its check only while decrypting
	var asked []string
	tr := &tray{h: refusingTrayHost{testTrayHost{api: f}, &asked}}
	for _, id := range []string{"core", "sysproxy", "tun", "capture"} {
		var was bool
		asked = nil
		for i := range 2 {
			tr.refreshMenu(false) // as it is opened
			tr.mu.Lock()
			items := tr.menu.Items()
			tr.mu.Unlock()
			at := slices.IndexFunc(items, func(it *mygo.MenuItem) bool { return it.ID == id })
			if at < 0 {
				t.Fatalf("no %s in the menu", id)
			}
			it := items[at]
			if i == 0 {
				was = it.IsChecked()
			} else if it.IsChecked() != was {
				t.Errorf("%s: checked %v after a click that did nothing", id, !was)
			}
			it.SetChecked(!it.IsChecked()) // MyGo does, before Click
			it.Click(it, nil)
		}
		if len(asked) != 2 || asked[0] != asked[1] {
			t.Errorf("%s: asked for %q", id, asked)
		}
	}
}

// refusingTrayHost notes what the menu asks for, and does none of it.
type refusingTrayHost struct {
	testTrayHost
	asked *[]string
}

func (h refusingTrayHost) runJob(_ func() error, msg string) { *h.asked = append(*h.asked, msg) }
func (h refusingTrayHost) showWindow(arg string)             { *h.asked = append(*h.asked, arg) }
func (h refusingTrayHost) setTUN(on bool)                    { *h.asked = append(*h.asked, fmt.Sprint("tun ", on)) }
