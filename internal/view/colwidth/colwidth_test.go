package colwidth

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// TestFit: widths chosen for two Chinese characters stay; a longer title
// widens its column to what the header needs; untitled and flexible
// columns are left alone.
func TestFit(t *testing.T) {
	in := []ui.TableColumn{
		{Title: "状态", ID: "status", Width: 50, Sortable: true},
		{Title: "方法", ID: "method", Width: 58, Sortable: true},
		{Title: "请求数", ID: "req", Width: 76, Sortable: true},
		{Title: "Status", ID: "status-en", Width: 50, Sortable: true},
		{Title: "Requests", ID: "req-en", Width: 20},
		{Title: "A Rather Long Column Title", ID: "min", MinWidth: 40},
		{Title: "", ID: "action", Width: 30, Fixed: true},
		{Title: "Flexible", ID: "flex"},
	}
	var out []ui.TableColumn
	var need func(title string) float32
	ui.NewTester(func(c *ui.Context) {
		out = Fit(c, append([]ui.TableColumn(nil), in...))
		th := c.Theme()
		need = func(title string) float32 {
			w, _ := c.MeasureText(0, ui.Span{Text: title, Size: th.FontSize, Weight: 600})
			return w + 2*th.Space(2.5)
		}
	}, 400, 300).Frame()
	if len(out) != len(in) {
		t.Fatalf("%d columns out of %d", len(out), len(in))
	}
	for i := range in {
		got, was := out[i], in[i]
		switch was.ID {
		case "status", "method", "req", "action", "flex":
			if got.Width != was.Width || got.MinWidth != was.MinWidth {
				t.Errorf("%s (%q) changed: width %v → %v, min %v → %v", was.ID, was.Title, was.Width, got.Width, was.MinWidth, got.MinWidth)
			}
		case "status-en", "req-en":
			if got.Width <= was.Width || got.Width < need(was.Title) || got.MinWidth != 0 {
				t.Errorf("%s (%q): width %v, the header needs %v", was.ID, was.Title, got.Width, need(was.Title))
			}
		case "min":
			if got.Width != 0 || got.MinWidth < need(was.Title) {
				t.Errorf("min: width %v, min %v, the header needs %v", got.Width, got.MinWidth, need(was.Title))
			}
		}
	}
	if in[3].Width != 50 {
		t.Error("the test's own table was changed")
	}
}

// TestText: the widest text decides, with the padding added.
func TestText(t *testing.T) {
	var short, long float32
	ui.NewTester(func(c *ui.Context) {
		short = Text(c, "monospace", 12, 2, "Info")
		long = Text(c, "monospace", 12, 2, "Info", "Warning", "Error")
	}, 200, 100).Frame()
	if short <= 2 || long <= short {
		t.Fatalf("Info %v, with Warning %v", short, long)
	}
}

// TestFittedCols: caches across repeated frames and invalidates on language,
// theme font/size/spacing changes, and explicit Invalidate.
func TestFittedCols(t *testing.T) {
	origLang := i18n.Lang()
	i18n.SetLang(i18n.ZH)
	defer i18n.SetLang(origLang)

	base := []ui.TableColumn{
		{Title: "状态", ID: "status", Width: 48, Sortable: true},
		{Title: "请求数", ID: "req", Width: 76, Sortable: true},
	}

	th := *ui.LightTheme()
	var fc FittedCols
	var got []ui.TableColumn
	buildCalls := 0
	tt := ui.NewTester(func(c *ui.Context) {
		cur := th
		c.SetTheme(&cur)
		got = fc.Get(c, func() []ui.TableColumn {
			buildCalls++
			out := make([]ui.TableColumn, len(base))
			for i, col := range base {
				col.Title = i18n.T(col.Title)
				out[i] = col
			}
			return out
		})
	}, 400, 200)

	if buildCalls != 1 {
		t.Fatalf("after initial frame: buildCalls = %d, want 1", buildCalls)
	}
	if len(got) != 2 || got[0].Title != "状态" {
		t.Fatalf("unexpected initial cols: %+v", got)
	}

	// Steady-state repeated frames reuse cached columns.
	tt.Frame()
	tt.Frame()
	if buildCalls != 1 {
		t.Fatalf("after steady frames: buildCalls = %d, want 1", buildCalls)
	}

	// Language change invalidates and re-fits.
	i18n.SetLang(i18n.EN)
	tt.Frame()
	if buildCalls != 2 {
		t.Fatalf("after lang change: buildCalls = %d, want 2", buildCalls)
	}
	if got[0].Title != i18n.T("状态") {
		t.Fatalf("lang title not updated: got %q, want %q", got[0].Title, i18n.T("状态"))
	}
	enWidth := got[0].Width

	// Steady-state frame in new language hits cache.
	tt.Frame()
	if buildCalls != 2 {
		t.Fatalf("after steady EN frame: buildCalls = %d, want 2", buildCalls)
	}

	// Theme font change invalidates.
	th.Font = "monospace"
	tt.Frame()
	if buildCalls != 3 {
		t.Fatalf("after font change: buildCalls = %d, want 3", buildCalls)
	}

	// Theme font size change invalidates.
	th.FontSize = 24
	tt.Frame()
	if buildCalls != 4 {
		t.Fatalf("after font size change: buildCalls = %d, want 4", buildCalls)
	}

	// Larger text does too, and widens headers (env.TableHead's size).
	tt.SetPreferences(ui.Preferences{TextScale: 2})
	tt.Frame()
	if buildCalls != 5 {
		t.Fatalf("after text scale change: buildCalls = %d, want 5", buildCalls)
	}
	if got[0].Width <= enWidth {
		t.Fatalf("larger text did not widen column: %v <= %v", got[0].Width, enWidth)
	}

	// Theme spacing change invalidates.
	th.Spacing = 10
	tt.Frame()
	if buildCalls != 6 {
		t.Fatalf("after spacing change: buildCalls = %d, want 6", buildCalls)
	}

	// Explicit Invalidate forces rebuild.
	fc.Invalidate()
	tt.Frame()
	if buildCalls != 7 {
		t.Fatalf("after Invalidate: buildCalls = %d, want 7", buildCalls)
	}
}
