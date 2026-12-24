package envtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesignCheck(t *testing.T) {
	const head = "package page; import (\"github.com/egoist/mygo/ui\"; \"github.com/egoist/mygo/ui/markdown\"; \"lanflow/internal/view/env\")\n" +
		"type frame struct { t *ui.Theme }\nconst some = 0.3\n\n" +
		"func view(c *ui.Context, el ui.Element, k *env.TokenSet, th *ui.Theme, fr frame, size, h float32, on *bool) {\n"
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
		{`el.Shadow(0, 1, 2, 0, ui.Transparent)`, ".Shadow(1)"},
		{`el.InsetShadow(0, 1, 2, 0, ui.Transparent)`, ".InsetShadow(1)"},
		{`el.Shadow(0, 0, 0, 0, k.Line).Radius(0)`, ""},
		{`el.Radius(size, size, 0, 0)`, ""},
		{`el.Background(ui.Hex("#fff"))`, "ui.Hex"},
		{`el.Background(ui.RGB(1, 2, 3))`, "ui.RGB"},
		{`el.Background(ui.RGBA(1, 2, 3, 1))`, "ui.RGBA"},
		{`ui.Button(c, "a")`, "ui.Button"},
		{`ui.PrimaryButton(c, "a")`, "ui.PrimaryButton"},
		{`ui.Switch(c, on)`, "ui.Switch"},
		{`ui.Segmented(c, nil, "a")`, "ui.Segmented"},
		{`ui.MenuButton(c, "a", nil)`, "ui.MenuButton"},
		{`ui.Modal(c, on, nil)`, "ui.Modal"},
		{`ui.Link(c, "a", "b")`, "ui.Link"},
		{`ui.Checkbox(c, on, "a")`, "ui.Checkbox"},
		{`ui.Progress(c, 0.5)`, "ui.Progress"},
		{`markdown.View(c, "a", nil)`, "markdown.View"},
		{`ui.ButtonBase(c)`, ""},

		{`el.Background(ui.Oklch(1, 2, 3))`, "ui.Oklch"},
		{`el.Background(ui.LightTheme().Accent)`, "ui.LightTheme"},
		{`el.Background(ui.DarkTheme().Accent)`, "ui.DarkTheme"},
		{`el.Background(ui.Color{R: 1, A: 255})`, "ui.Color{}"},
		{`cols := []ui.Color{{R: 1, A: 255}}; _ = cols`, "ui.Color{}"},
		{`cols := map[string]ui.Color{"a": {R: 1}}; _ = cols`, "ui.Color{}"},
		{`cols := []ui.Color{k.Main, k.Up}; _ = cols`, ""},
		{`el.Background(ui.Transparent)`, ""},

		{`el.Background(c.Theme().Surface)`, "Surface of MyGo's theme"},
		{`t := c.Theme(); el.Background(t.Accent)`, "Accent of MyGo's theme"},
		{`t := *c.Theme(); el.Background(t.Accent)`, "Accent of MyGo's theme"},
		{`el.TextColor(th.Text)`, "Text of MyGo's theme"},
		{`el.TextColor(fr.t.TextMuted)`, "TextMuted of MyGo's theme"},
		{`t := *c.Theme(); t.Border = k.Line; t.FontSize = size; ui.Themed(c, &t)`, ""},
		{`_ = c.Theme().Space(size)`, ""},

		{`el.Background(k.Card.Alpha(0.5))`, ".Alpha(0.5)"},
		{`el.Background(k.Card.Alpha(0.5 + 0.5*size))`, ".Alpha(0.5)"},
		{`a := float32(0.4); el.Background(k.Card.Alpha(a))`, ".Alpha(0.4)"},
		{`a := size; if *on { a = 0.4 }; el.Background(k.Card.Alpha(a))`, ".Alpha(0.4)"},
		{`el.Opacity(0.55)`, ".Opacity(0.55)"},
		{`el.Background(k.Card.Alpha(some))`, ".Alpha(0.3)"},
		{`el.Background(k.Card.Mix(k.Track, 0.5))`, ".Mix(0.5)"},
		{`el.Background(k.Card.Alpha(size)).Background(k.Card.Alpha(0)).Background(k.Card.Mix(k.Track, h))`, ""},
		{`a := float32(1); if *on { a = env.Faded }; el.Background(k.Card.Alpha(a))`, ""},

		{`env.Text(c, env.TextBody, "a").TextColor(k.Accent)`, "text in Accent"},
		{`env.Text(c, env.TextBody, "a").TextColor(env.ToneOf(c, "red").Dot)`, "text in Dot"},
		{`env.Text(c, env.TextBody, "a").TextColor(k.Routes[0])`, "text in Routes"},
		{`env.Text(c, env.TextBody, "a").TextColor(k.Bad.Alpha(size))`, "text in Bad"},
		{`col := k.Muted; if *on { col = k.Warn }; env.Text(c, env.TextBody, "a").TextColor(col)`, "text in Warn"},
		{`ui.RichText(c, ui.Span{Text: "a", Color: k.Ok})`, "text in Ok"},
		{`ui.RichText(c, []ui.Span{{Text: "a", Color: k.Ok}}...)`, "text in Ok"},
		{`el.Draw(func(p *ui.Painter, r ui.Rect) { p.Text(r.X, r.Y, "a", size, k.Main) })`, "text in Main"},
		{`ui.Box(c).TextColor(k.Warn).Children(func() { env.Text(c, env.TextBody, "a") })`, "text in Warn"},
		{`ui.Box(c).TextColor(k.Warn).Shrink(0).Children(func() { kit.Icon(c, "warn", size) })`, ""},
		{`ui.Icon(c, nil).Size(size, size).TextColor(k.Main)`, ""},
		{`env.Progress(c, 1, "a").FillWidth().TextColor(k.Warn)`, ""},
		{`env.Text(c, env.TextBody, "a").TextColor(k.OnAccent)`, ""},

		{`env.TryAccent("a", x, x)`, "TryAccent"},

		{`el.Gap(14).Padding(0, 24, 48).Margin(-4)`, ""},
		{`el.Gap(48)`, ".Gap(48): off the scale"},
		{`el.PaddingX(7)`, ".PaddingX(7): off the scale"},
		{`el.Padding(12, 5+2)`, ".Padding(7): off the scale"},
		{`el.Radius(3) // design-ok: 图表里的细条`, ""},
		{`el.Radius(3) // design-ok:`, "design-ok without a reason"},
	} {
		bad, err := designProblemsIn(map[string][]byte{"page.go": []byte(head + "\t" + tc.line + "\n}\n")})
		if err != nil {
			t.Fatalf("%s: %v", tc.line, err)
		}
		got := strings.Join(bad, "\n")
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) || got != "" && !strings.Contains(got, "page.go:6: ") && !strings.Contains(got, "page.go:3: ") {
			t.Errorf("%s: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

// Only env's own controls may use MyGo's, and what the check reads of a package
// may be in another of its files.
func TestDesignCheckPackage(t *testing.T) {
	const imports = "import (\"github.com/egoist/mygo/ui\"; \"github.com/egoist/mygo/ui/markdown\")\n"
	const link = imports + "func Link(c *ui.Context) ui.Element { return ui.Link(c, \"a\", \"b\") }\n"
	for _, tc := range []struct {
		name string
		src  map[string]string
		want string // "" passes
	}{
		{"env's wrapper", map[string]string{"a.go": "package env; " + link}, ""},
		{"a page's function of its name", map[string]string{"a.go": "package page; " + link}, "ui.Link"},
		{"env's wrapper of another", map[string]string{"a.go": "package env; " + imports + "func Link(c *ui.Context) { ui.Checkbox(c, nil, \"a\") }"}, "ui.Checkbox"},
		{"another function of env", map[string]string{"a.go": "package env; " + imports + "func Note(c *ui.Context) { markdown.View(c, \"a\", nil) }"}, "markdown.View"},
		{"TryAccent within env", map[string]string{"a.go": "package env; func Pick() { TryAccent() }"}, "TryAccent"},
		{"a constant elsewhere", map[string]string{"a.go": "package page; const veil = 0.4", "b.go": "package page; func f(k T) { k.Card.Alpha(veil) }"}, "a.go:1: .Alpha(0.4)"},
		{"a parameter of its name", map[string]string{"a.go": "package page; const veil = 0.4", "b.go": "package page; func f(k T, veil float32) { k.Card.Alpha(veil) }"}, ""},
		{"a constant of one system", map[string]string{"a.go": "package page; const veil = 1", "b.go": "package page; const veil = 0.4",
			"c.go": "package page; func f(k T) { k.Card.Alpha(veil) }"}, "b.go:1: .Alpha(0.4)"},
		{"a variable in what was not read", map[string]string{"a.go": "package page; func f(k T, on bool) { a := 1.0; if on { a = 0.4 }; g(map[string]T{x.Y: k.Card.Alpha(a)}) }"}, ".Alpha(0.4)"},
		{"a theme elsewhere", map[string]string{"a.go": "package page; " + imports + "var th *ui.Theme",
			"b.go": "package page; func f() { use(th.Accent) }"}, "b.go:1: Accent of MyGo's theme"},
		{"a theme in a struct elsewhere", map[string]string{"a.go": "package page; " + imports + "type frame struct{ t *ui.Theme }",
			"b.go": "package page; func f(fr *frame) { use(fr.t.Accent) }"}, "b.go:1: Accent of MyGo's theme"},
	} {
		src := map[string][]byte{}
		for path, s := range tc.src {
			src[path] = []byte(s)
		}
		bad, err := designProblemsIn(src)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := strings.Join(bad, "\n"); tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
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
