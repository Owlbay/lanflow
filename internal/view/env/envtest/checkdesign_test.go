package envtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesignCheck(t *testing.T) {
	const head = "package page\n\nimport \"github.com/egoist/mygo/ui\"\n\nfunc view(c *ui.Context, el ui.Element, size, h float32, on *bool) {\n"
	for _, tc := range []struct{ line, want string }{ // want "" passes
		{`ui.Text(c, "a").FontSize(13)`, ".FontSize(13)"},
		{`ui.Text(c, "a").FontSize(float32(13))`, ".FontSize(13)"},
		{`ui.Text(c, "a").FontSize(min(13, size))`, ".FontSize(13)"},
		{`ui.Text(c, "a").FontSize(max(size, float32(h*2)))`, ".FontSize(2)"},
		{`ui.Text(c, "a").FontSize(min(size, h))`, ""},
		{`ui.Text(c, "a").FontSize(size)`, ""},
		{`el.FontWeight(600)`, ".FontWeight(600)"},
		{`el.Radius(18, 18, 0, 0)`, ".Radius(18)"},
		{`el.Radius(h / 2)`, ""},
		{`el.Shadow(0, 1, 2, 0, ui.Transparent)`, ".Shadow(0)"},
		{`el.InsetShadow(0, 1, 2, 0, ui.Transparent)`, ".InsetShadow(0)"},
		{`el.Background(ui.Hex("#fff"))`, "ui.Hex"},
		{`el.Background(ui.RGB(1, 2, 3))`, "ui.RGB"},
		{`el.Background(ui.RGBA(1, 2, 3, 1))`, "ui.RGBA"},
		{`ui.Button(c, "a")`, "ui.Button"},
		{`ui.PrimaryButton(c, "a")`, "ui.PrimaryButton"},
		{`ui.Switch(c, on)`, "ui.Switch"},
		{`ui.Segmented(c, nil, "a")`, "ui.Segmented"},
		{`ui.MenuButton(c, "a", nil)`, "ui.MenuButton"},
		{`ui.Modal(c, on, nil)`, "ui.Modal"},
		{`ui.ButtonBase(c)`, ""},
		{`el.Gap(14).Padding(0, 24, 48).Margin(-4)`, ""},
		{`el.Gap(48)`, ".Gap(48): off the scale"},
		{`el.PaddingX(7)`, ".PaddingX(7): off the scale"},
		{`el.Padding(12, 5+2)`, ".Padding(7): off the scale"},
		{`el.Radius(3) // design-ok: 图表里的细条`, ""},
		{`el.Radius(3) // design-ok:`, "design-ok without a reason"},
	} {
		bad, err := designProblemsIn("page.go", []byte(head+"\t"+tc.line+"\n}\n"))
		if err != nil {
			t.Fatalf("%s: %v", tc.line, err)
		}
		got := strings.Join(bad, "\n")
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) || got != "" && !strings.Contains(got, "page.go:6: ") {
			t.Errorf("%s: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestDesignCheckFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := designProblems(dir); err == nil {
		t.Error("a directory without Go files passes")
	}
	const bad = "package page\n\nimport ui2 \"github.com/egoist/mygo/ui\"\n\nvar red = ui2.Hex(\"#f00\")\n"
	for _, name := range []string{"page.go", "phone.go", "page_test.go", "sub/page.go"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := designProblems(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[0], "page.go:5") || !strings.Contains(got[1], "phone.go:5") {
		t.Errorf("got %q, want the page and its phone file", got)
	}
	if got, err = designProblems(dir, "page.go"); err != nil || len(got) != 1 || !strings.Contains(got[0], "phone.go:5") {
		t.Errorf("without page.go: got %q (%v), want the phone file", got, err)
	}
}
