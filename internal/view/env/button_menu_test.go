package env_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestButtonMenu: a button with a menu opens and closes it with a click,
// closes it with Esc, after which Enter opens it again at once, and says to
// a screen reader what it is. On a computer it shows its tip.
func TestButtonMenu(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		clicked, chosen := 0, ""
		tt := frame(form, false, ui.Preferences{}, func(c *ui.Context) {
			ui.Row(c).Padding(20).Gap(8).Children(func() {
				env.Button(c.Key("add"), env.Btn{Label: "导入", Icon: "plus", Tip: "⌘I", OnClick: func() { clicked++ }, Menu: func(c *ui.Context, m *ui.Menu) {
					for _, item := range []string{"从链接", "从文件"} {
						if m.Item(item).Chosen() {
							chosen = item
						}
					}
				}})
				env.Button(c.Key("test"), env.Btn{Label: "测速", Icon: "bolt", IconOnly: true, Tip: "⌘R"})
				env.Button(c.Key("off"), env.Btn{Label: "停用", Disabled: true, Menu: func(_ *ui.Context, m *ui.Menu) { m.Item("无") }})
			})
		})
		shows := func(when string, want bool) {
			t.Helper()
			tt.Frame()
			if got := slices.Equal(tt.Menu(), []string{"从链接", "从文件"}); got != want {
				t.Errorf("form %d, %s: the menu shows %v, want %v: %q", form, when, got, want, tt.Menu())
			}
		}
		press := func(label string) {
			t.Helper()
			b, ok := tt.AccessByRole(ui.RoleMenuButton, label)
			if !ok {
				t.Fatalf("form %d: no menu button %s", form, label)
			}
			tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		}
		shows("before", false)
		press("导入")
		shows("clicked", true)
		press("导入")
		shows("clicked again", false)
		press("导入") // without any delay
		shows("clicked a third time", true)
		tt.Key(0, ui.KeyEscape)
		shows("after Esc", false)
		tt.Key(0, ui.KeyEnter)
		shows("Enter after Esc", true)
		if err := tt.ChooseMenuItem("从文件"); err != nil || chosen != "从文件" || clicked != 0 {
			t.Errorf("form %d: chose %q, OnClick ran %d times: %v", form, chosen, clicked, err)
		}
		tt.Advance(time.Second)
		press("停用")
		if tt.Frame(); len(tt.Menu()) > 0 {
			t.Errorf("form %d: a disabled button opens %q", form, tt.Menu())
		}

		wantAdd, wantTest := "", ""
		if form == env.FormDesktop {
			wantAdd, wantTest = "⌘I", "测速 (⌘R)"
		}
		add, _ := tt.AccessByRole(ui.RoleMenuButton, "导入")
		test, _ := tt.AccessByRole(ui.RoleButton, "测速")
		if add.Description != wantAdd || test.Description != wantTest {
			t.Errorf("form %d: the tips are %q and %q, want %q and %q", form, add.Description, test.Description, wantAdd, wantTest)
		}
		tt.Move(test.Bounds.X+5, test.Bounds.Y+5)
		tt.Advance(2 * time.Second)
		tt.Frame()
		if got := slices.Contains(tt.Texts(), "测速 (⌘R)"); got != (form == env.FormDesktop) {
			t.Errorf("form %d: the tip shows: %v", form, got)
		}
	}
	if a, b := (&env.Env{Mac: true}).KeyTip("R"), (&env.Env{}).KeyTip("R"); a != "⌘R" || b != "Ctrl+R" {
		t.Errorf("the shortcuts are %q and %q", a, b)
	}
}

// A button folded into ⋯ keeps its menu there.
func TestButtonMenuFolded(t *testing.T) {
	chosen := ""
	tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		env.PageHeader(c, "订阅", "", func() {
			env.HeaderTools(c, env.Tools{Buttons: []env.Btn{
				{Label: "Import a subscription", Icon: "plus", Menu: func(_ *ui.Context, m *ui.Menu) {
					if m.Item("从链接").Chosen() {
						chosen = "从链接"
					}
				}},
				{Label: "Update all of the subscriptions", Icon: "refresh"},
			}})
		})
	})
	tt.SetSize(240, 300)
	for range 4 {
		tt.Frame()
	}
	more, ok := tt.AccessByRole(ui.RoleMenuButton, "更多")
	if !ok {
		t.Fatalf("no ⋯: %q", tt.Texts())
	}
	tt.ClickAt(more.Bounds.X+more.Bounds.W/2, more.Bounds.Y+more.Bounds.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("Import a subscription", "从链接"); err != nil || chosen != "从链接" {
		t.Errorf("chose %q: %v, menu %q", chosen, err, tt.Menu())
	}
}
