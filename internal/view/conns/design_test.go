package conns_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func TestDesign(t *testing.T) { envtest.CheckDesign(t, ".") }

// TestEnglishSearchAtMinimumWindow: in English, in the smallest window, the
// header's search field is env.SearchBoxMin wide at least, or an icon.
func TestEnglishSearchAtMinimumWindow(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	s := view.New(fake.NewInstant(), view.Options{Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, view.MinWidth, view.MinHeight)
	if err := tt.Click(env.Title(env.Conns)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pause, ok := tt.AccessByRole(ui.RoleButton, i18n.T("暂停"))
	if !ok {
		t.Fatalf("no 暂停: %q", tt.Texts())
	}
	for _, a := range tt.AccessAll() {
		if !a.Search || a.Bounds.Y > pause.Bounds.Y+pause.Bounds.H {
			continue
		}
		// The field's frame starts where the page's ground ends, left of
		// its text; it ends a gap of 8 before 暂停.
		im := tt.Image()
		x, y := int(a.Bounds.X), int(a.Bounds.Y+a.Bounds.H/2)+8
		for x > 0 && im.RGBAAt(x, y).R > 250 {
			x--
		}
		if w := pause.Bounds.X - 8 - float32(x); w < env.SearchBoxMin-2 {
			t.Errorf("the search field is %v wide", w)
		}
		return
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.T("搜索连接")); !ok {
		t.Errorf("neither a search field nor its icon: %q", tt.Texts())
	}
}
