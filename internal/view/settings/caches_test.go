package settings

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestCacheRowShowsSizesAndCleans: 设置 › 数据 lists the caches with their
// sizes; 「清理缓存」 removes them, toasts what was freed and the row shows
// what is left.
func TestCacheRowShowsSizesAndCleans(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.Shows = func(env.Page) bool { return false } // the user has left by the end
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 1200) // 数据 is below 菜单栏显示 on the left
	tt.Frame()
	if !tt.HasText("图标 1.2 MB · 内核版本列表 18.0 KB · 内核缓存 128.0 KB · 旧日志 5.0 MB · 共 6.3 MB") {
		t.Fatalf("cache sizes missing: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleButton, "清理缓存")
	tt.Frame()
	if len(r.toasts) != 1 || !strings.HasPrefix(r.toasts[0], "已清理 6.2 MB") {
		t.Fatalf("toasts after cleaning: %q", r.toasts)
	}
	if !tt.HasText("内核缓存 128.0 KB · 共 128.0 KB") {
		t.Errorf("the row should show what is left: %q", tt.Texts())
	}
}

// TestCacheNamesFollowLanguage: the names of the caches change with the
// language, while the row shows.
func TestCacheNamesFollowLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	e, _ := testEnv(fake.NewInstant())
	tt := ui.NewTester(New(e).View, 1000, 1200)
	for _, x := range []struct{ lang, want string }{
		{i18n.ZH, "图标 1.2 MB · 内核版本列表 18.0 KB · 内核缓存 128.0 KB · 旧日志 5.0 MB · 共 6.3 MB"},
		{i18n.EN, "Icons 1.2 MB · Core release lists 18.0 KB · Core cache 128.0 KB · Rotated logs 5.0 MB · 6.3 MB in total"},
		{i18n.ZH, "图标 1.2 MB · 内核版本列表 18.0 KB · 内核缓存 128.0 KB · 旧日志 5.0 MB · 共 6.3 MB"},
	} {
		i18n.SetLang(x.lang)
		tt.Frame()
		tt.Frame()
		if !tt.HasText(x.want) {
			t.Fatalf("no %q: %q", x.want, tt.Texts())
		}
	}
}

// TestCacheRowOnPhone: a phone says the total alone, on one line, and as any
// other that there is nothing to clean.
func TestCacheRowOnPhone(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	items := []app.CacheItem{{Name: "图标", Bytes: 1 << 20}, {Name: "旧日志", Bytes: 5 << 20}}
	for _, x := range []struct{ lang, brief, full, none string }{
		{i18n.ZH, "共 6.0 MB", "图标 1.0 MB · 旧日志 5.0 MB · 共 6.0 MB", "没有可清理的缓存"},
		{i18n.EN, "6.0 MB in total", "图标 1.0 MB · 旧日志 5.0 MB · 6.0 MB in total", "Nothing to clean"},
	} {
		i18n.SetLang(x.lang)
		if got := cacheSummary(items, true); got != x.brief {
			t.Errorf("on a phone %q, want %q", got, x.brief)
		}
		if got := cacheSummary(items, false); got != x.full {
			t.Errorf("elsewhere %q, want %q", got, x.full)
		}
		for _, brief := range []bool{true, false} {
			if got := cacheSummary(nil, brief); got != x.none {
				t.Errorf("nothing, brief %v: %q, want %q", brief, got, x.none)
			}
		}
	}
}
