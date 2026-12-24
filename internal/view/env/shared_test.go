package env_test

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// looks runs f under each appearance, with and without increased contrast.
func looks(t *testing.T, f func(t *testing.T, dark bool, p ui.Preferences)) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%v high=%v", dark, high), func(t *testing.T) {
				f(t, dark, ui.Preferences{HighContrast: high, ReduceMotion: true})
			})
		}
	}
}

func colorAt(img *image.RGBA, x, y float32) ui.Color {
	px := img.RGBAAt(int(x), int(y))
	return ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}
}

// hasColor reports whether r has a pixel within a rounding of col.
func hasColor(tt *ui.Tester, r ui.Rect, col ui.Color) bool {
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 3 }
	img := tt.Image()
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if px := colorAt(img, x, y); near(px.R, col.R) && near(px.G, col.G) && near(px.B, col.B) {
				return true
			}
		}
	}
	return false
}

// large makes texts wide enough to have pixels of their plain color.
func large(p ui.Preferences) ui.Preferences {
	p.TextScale = 3
	return p
}

// TestLinks: links are in AccentText, in a page and in Markdown, and open
// what they lead to; Markdown follows the appearance while it is shown.
func TestLinks(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		var k env.TokenSet
		var opened []string
		var bold ui.Rect
		tt := frame(env.FormDesktop, dark, large(p), func(c *ui.Context) {
			k = *env.Tokens(c)
			ui.Column(c).Padding(10).Gap(10).AlignItems(ui.Start).Children(func() {
				env.Link(c, "github", "https://example.com/a").FontSize(40).FontWeight(700)
				ui.Column(c).FillWidth().Draw(func(_ *ui.Painter, r ui.Rect) { bold = r }).Children(func() {
					env.Markdown(c, "[**notes**](https://example.com/b)", func(u string) { opened = append(opened, u) })
				})
			})
		})
		check := func(when string) {
			t.Helper()
			link, ok := tt.Find("github")
			if !ok || !hasColor(tt, link, k.AccentText) {
				t.Errorf("%s: the link is not in AccentText %v", when, k.AccentText)
			}
			if !hasColor(tt, bold, k.AccentText) {
				t.Errorf("%s: the link in Markdown is not in AccentText %v", when, k.AccentText)
			}
		}
		check("first")
		tt.SetDark(!dark)
		tt.Frame()
		tt.Frame()
		check("other appearance")
		if err := tt.Click("github"); err != nil {
			t.Fatal(err)
		}
		tt.ClickAt(bold.X+20, bold.Y+bold.H/2)
		if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com/a" {
			t.Errorf("the link opened %q", got)
		}
		if len(opened) != 1 || opened[0] != "https://example.com/b" {
			t.Errorf("the link in Markdown opened %q", opened)
		}
	})
}

// TestTextArea: a field of several lines has the edges of one of a single line
// with the focus, with an error and under increased contrast, and its
// placeholder's color.
func TestTextArea(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		// edge is what is drawn over the middle of the top of the field named.
		edge := func(tt *ui.Tester, name string) (out [6]ui.Color) {
			a, ok := tt.Access(name)
			if !ok {
				t.Fatalf("no %q", name)
			}
			img := tt.Image()
			for i := range out {
				out[i] = colorAt(img, a.Bounds.X+a.Bounds.W/2, a.Bounds.Y-3+float32(i))
			}
			return out
		}
		var plain, focus [6]ui.Color
		for _, err := range []string{"", "不对"} {
			one, more := "", ""
			tt := frame(env.FormDesktop, dark, p, func(c *ui.Context) {
				ui.Column(c).Padding(20).Gap(20).Width(300).Children(func() {
					env.Input(c, &one, err).Label("one")
					env.TextArea(c, &more, false, err).Label("more")
				})
			})
			if a, _ := tt.Access("more"); a.Invalid != (err != "") {
				t.Errorf("error %q: Invalid is %v", err, a.Invalid)
			}
			rest := edge(tt, "more")
			if want := edge(tt, "one"); rest != want {
				t.Errorf("error %q: the edge is %v, a single line's %v", err, rest, want)
			}
			tt.Key(0, ui.KeyTab)
			tt.Advance(time.Second)
			want := edge(tt, "one")
			tt.Key(0, ui.KeyTab)
			tt.Advance(time.Second)
			if a, _ := tt.Access("more"); !a.Focused {
				t.Fatal("no focus")
			}
			got := edge(tt, "more")
			if got != want {
				t.Errorf("error %q, with the focus: the edge is %v, a single line's %v", err, got, want)
			}
			if err == "" {
				plain, focus = rest, got
				if plain == focus {
					t.Error("the focus does not show")
				}
			} else if rest == plain || got == focus {
				t.Error("the error does not show")
			}
		}

		var k env.TokenSet
		empty := ""
		tt := frame(env.FormDesktop, dark, large(p), func(c *ui.Context) {
			k = *env.Tokens(c)
			env.TextArea(c, &empty, false, "").Label("more").Placeholder("████")
		})
		// Inside the edge, which has the same color under increased contrast.
		a, _ := tt.Access("more")
		n, img := 0, tt.Image()
		for y := a.Bounds.Y + 4; y < a.Bounds.Y+a.Bounds.H-4; y++ {
			for x := a.Bounds.X + 4; x < a.Bounds.X+a.Bounds.W-4; x++ {
				if colorAt(img, x, y) == k.Placeholder {
					n++
				}
			}
		}
		if n < 500 { // the blocks, not the edges of another color's
			t.Errorf("%d pixels of the placeholder are %v", n, k.Placeholder)
		}
	})
}

// TestProgress: the bar is of Main on Track, and takes another color.
func TestProgress(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		var k env.TokenSet
		tt := frame(env.FormDesktop, dark, p, func(c *ui.Context) {
			k = *env.Tokens(c)
			ui.Column(c).Padding(20).Gap(20).Children(func() {
				env.Progress(c, 0.5, "done").Width(200)
				env.Progress(c, 0.5, "used").Width(200).TextColor(k.Bad)
			})
		})
		for name, fill := range map[string]ui.Color{"done": k.Main, "used": k.Bad} {
			a, ok := tt.AccessByRole(ui.RoleProgress, name)
			if !ok {
				t.Fatalf("no bar %q", name)
			}
			b, img := a.Bounds, tt.Image()
			if got := colorAt(img, b.X+50, b.Y+b.H/2); got != fill {
				t.Errorf("%s: filled with %v, want %v", name, got, fill)
			}
			if got := colorAt(img, b.X+150, b.Y+b.H/2); got != k.Track {
				t.Errorf("%s: the rest is %v, want Track %v", name, got, k.Track)
			}
		}
	})
}

// TestCodeTheme: code reads at 4.5:1 on what an editor and a diff draw behind
// it: comments, line numbers and signs everywhere, the rest on the lines.
func TestCodeTheme(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		var ct *editor.Theme
		// grounds are the colors behind the texts of the diff of two texts.
		grounds := func(old, new string) (out []ui.Color) {
			d := &editor.DiffState{Old: editor.NewBuffer(old), New: editor.NewBuffer(new), Layout: editor.DiffUnified}
			tt := frame(env.FormDesktop, dark, p, func(c *ui.Context) {
				ct = env.CodeTheme(c)
				if env.CodeTheme(c) != ct {
					t.Error("another theme every time")
				}
				d.Theme = ct
				editor.DiffView(c, d).Fill()
			})
			tt.Frame()
			img := tt.Image()
			for y := float32(0); y < 300; y++ {
				run := 0
				for x := float32(1); x < 400; x++ {
					col := colorAt(img, x, y)
					if run++; col != colorAt(img, x-1, y) {
						run = 0
					}
					if run == 16 && !slices.Contains(out, col) { // wider than a stroke
						out = append(out, col)
					}
				}
			}
			return out
		}
		check := func(what string, fg ui.Color, on []ui.Color) {
			t.Helper()
			for _, bg := range on {
				if r := contrastOf(fg, bg); r < 4.5 {
					t.Errorf("%s %v on %v: %.2f", what, fg, bg, r)
				}
			}
		}
		for _, side := range []struct {
			name     string
			old, new string
			sign     func() ui.Color
		}{
			{"added", "", "a\nb\nc\n", func() ui.Color { return ct.Added }},
			{"deleted", "a\nb\nc\n", "", func() ui.Color { return ct.Deleted }},
		} {
			on := grounds(side.old, side.new)
			if len(on) < 3 {
				t.Fatalf("%s: only %v behind", side.name, on)
			}
			check(side.name, side.sign(), on)
			check("line number", ct.LineNumber, []ui.Color{ct.Background})
			for kind, s := range ct.Tokens {
				if editor.TokenKind(kind) == editor.TokenInserted {
					continue // of a patch: not what a YAML or a script has
				}
				check(fmt.Sprintf("%s: token %d", side.name, kind), s.Color, on)
			}
		}
		words := grounds("# one two three four five\n", "# one 2222222222 three four five\n")
		if len(words) < 6 {
			t.Fatalf("only %v behind changed words", words)
		}
		check("comment on changed words", ct.Tokens[editor.TokenComment].Color, words)
		check("active line's number", ct.ActiveLineNumber, []ui.Color{ct.ActiveLine.Over(ct.Background)})
	})
}

// TestCodeFound: what the find bar finds in code reads at 4.5:1 on what the
// editor draws behind it, all layers of it, and the current one is told from
// the others.
func TestCodeFound(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		env.EachAccent(func(accent string) {
			buf := editor.NewBuffer("\n\n\n\n\nlog log\nlog\nlogs\n")
			st := &editor.State{Buffer: buf}
			var ct *editor.Theme
			tt := frame(env.FormDesktop, dark, p, func(c *ui.Context) {
				ct = env.CodeTheme(c)
				st.Theme = ct
				editor.View(c, st).Fill().AutoFocus()
			})
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyF)
			tt.Frame()
			tt.Type("log")
			tt.Frame()
			tt.Advance(time.Second)
			// The grounds are as wide as the word over its letters.
			var found []ui.Color
			img := tt.Image()
			for y := float32(60); y < 200; y++ { // under the bar
				run := 0
				for x := float32(1); x < 200; x++ {
					col := colorAt(img, x, y)
					if run++; col != colorAt(img, x-1, y) {
						run = 0
					}
					if run == 16 && col != ct.Background && col != ct.ActiveLine.Over(ct.Background) && !slices.Contains(found, col) {
						found = append(found, col)
					}
				}
			}
			// The current one, the same word elsewhere, and a part of one.
			current := ct.InactiveSelection.Over(ct.Occurrence.Over(ct.CurrentMatch))
			want := []ui.Color{current, ct.Occurrence.Over(ct.Match), ct.Match}
			if len(found) != len(want) {
				t.Fatalf("accent %q: found on %v, want %v", accent, found, want)
			}
			for i := range want {
				if d := apart(found[i], want[i]); d > 6 { // of rounding
					t.Errorf("accent %q: found on %v, want %v", accent, found, want)
				}
			}
			if d := apart(found[0], found[1]); d < 40 {
				t.Errorf("accent %q: the current match on %v is like others on %v", accent, found[0], found[1])
			}
			for kind, s := range ct.Tokens {
				if editor.TokenKind(kind) == editor.TokenInserted {
					continue // as in TestCodeTheme
				}
				for _, bg := range append(found, ct.CurrentMatch) {
					if r := contrastOf(s.Color, bg); r < 4.5 {
						t.Errorf("accent %q: token %d %v on %v: %.2f", accent, kind, s.Color, bg, r)
					}
				}
			}
			if r := contrastOf(ct.MatchingBracket, ct.Background); r < 3 {
				t.Errorf("accent %q: the bracket's outline: %.2f", accent, r)
			}
		})
	})
}

// TestCodeSelected: selected code reads at 4.5:1 whatever is behind it, on the
// words changed in a diff too, with the focus and without.
func TestCodeSelected(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		env.EachAccent(func(accent string) {
			d := &editor.DiffState{Old: editor.NewBuffer("one 1111111111 two\n"), New: editor.NewBuffer("one 2222222222 two\n"), Layout: editor.DiffSplit}
			var ct *editor.Theme
			tt := frame(env.FormDesktop, dark, p, func(c *ui.Context) {
				ct = env.CodeTheme(c)
				d.Theme = ct
				editor.DiffView(c, d).Fill()
			})
			tt.Frame()
			// All colors wider than a stroke in the changed line of a side.
			line := func(x0 float32) (out []ui.Color) {
				img := tt.Image()
				for y := float32(0); y < 60; y++ {
					run := 0
					for x := x0 + 1; x < x0+200; x++ {
						col := colorAt(img, x, y)
						if run++; col != colorAt(img, x-1, y) {
							run = 0
						}
						if run == 6 && !slices.Contains(out, col) {
							out = append(out, col)
						}
					}
				}
				return out
			}
			before := [2][]ui.Color{line(0), line(200)}
			for i, x := range []float32{120, 320} {
				tt.ClickAt(x, 10)
				tt.Frame()
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Frame()
				tt.Advance(time.Second)
				if got := line(float32(i) * 200); !slices.Contains(got, ct.Selection) {
					t.Fatalf("accent %q: side %d shows %v, not the selection %v", accent, i, got, ct.Selection)
				}
			}
			// The first side has lost the focus.
			for i, want := range []ui.Color{ct.InactiveSelection, ct.Selection} {
				got := line(float32(i) * 200)
				if !slices.Contains(got, want) {
					t.Errorf("accent %q: side %d shows %v, not the selection %v", accent, i, got, want)
				}
				for _, bg := range got {
					if bg == want || slices.Contains(before[i], bg) {
						continue
					}
					t.Errorf("accent %q: side %d: the selection is %v over something, want %v", accent, i, bg, want)
				}
			}
		})
	})
}

// apart is how far a is from b, over the channels.
func apart(a, b ui.Color) (d int) {
	for _, c := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}} {
		d += int(max(c[0], c[1]) - min(c[0], c[1]))
	}
	return d
}

// TestEdge: a box set in has a line of Line around it, of Outline under
// increased contrast, and so have the heads of MyGo's tables.
func TestEdge(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		var k env.TokenSet
		var line, border ui.Color
		tt := frame(env.FormDesktop, dark, p, func(c *ui.Context) {
			k, line, border = *env.Tokens(c), env.Edge(c), c.Theme().Border
			env.Frame(c, ui.Box(c)).Size(100, 60).Margin(20)
			env.LongText(c, "error", false).Size(100, 60).Margin(20)
		})
		want := k.Line
		if p.HighContrast {
			want = k.Outline
		}
		if line != want || border != want {
			t.Errorf("Edge is %v, the theme's Border %v, want %v", line, border, want)
		}
		on := want.Over(k.Bg)
		for i, y := range []float32{50, 150} {
			if got := colorAt(tt.Image(), 20, y); got != on {
				t.Errorf("box %d: the line is %v, want %v", i, got, on)
			}
		}
	})
}

// TestHighlight: what a search finds is in MarkText on Mark.
func TestHighlight(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		var k env.TokenSet
		tt := frame(env.FormDesktop, dark, large(p), func(c *ui.Context) {
			k = *env.Tokens(c)
			env.Highlight(c, "IIII", "iiii", k.Bad).FontSize(60).FontWeight(700)
		})
		all := ui.Rect{W: 400, H: 300}
		if !hasColor(tt, all, k.Mark.Over(k.Bg)) || !hasColor(tt, all, k.MarkText) || hasColor(tt, all, k.Bad) {
			t.Errorf("not in MarkText %v on Mark %v", k.MarkText, k.Mark)
		}
	})
}

// TestErrorText: what is wrong is an alert in BadText under a field, in a
// dialog and on a page.
func TestErrorText(t *testing.T) {
	looks(t, func(t *testing.T, dark bool, p ui.Preferences) {
		var k env.TokenSet
		value, shown := "", ""
		tt := frame(env.FormDesktop, dark, large(p), func(c *ui.Context) {
			k = *env.Tokens(c)
			ui.Column(c).Children(func() {
				env.Input(c, &value, "IIIII1").Label("field")
				env.DialogError(c, "IIIII2", &shown)
				env.ErrorText(c, "IIIII3")
			})
		})
		for _, s := range []string{"IIIII1", "IIIII2", "IIIII3"} {
			a, ok := tt.AccessByRole(ui.RoleAlert, s)
			if !ok {
				t.Errorf("%s is no alert", s)
			} else if !hasColor(tt, a.Bounds, k.BadText) {
				t.Errorf("%s is not in BadText %v", s, k.BadText)
			}
		}
	})
}

// TestExpandButton: the button that enlarges a dialog is reached and pressed
// with the keyboard, says what it does, and does not move what is under it.
func TestExpandButton(t *testing.T) {
	var body [2]float32
	for i, with := range []bool{false, true} {
		open, big := true, false
		tt := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			o := env.DialogOptions{Title: "反馈", Width: 300}
			if with {
				o.Expanded = &big
			}
			env.Dialog(c, &open, o, func() { ui.Text(c, "body") }, nil)
		}), 500, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		tt.Advance(time.Second)
		title, _ := tt.Find("反馈")
		r, _ := tt.Find("body")
		body[i] = r.Y - title.Y
		if !with {
			continue
		}
		b, ok := tt.AccessByRole(ui.RoleButton, "放大窗口")
		if !ok || b.Bounds.W < 32 || b.Bounds.H < 32 {
			t.Fatalf("the button is %v at %v, less than a Control", ok, b.Bounds)
		}
		for range 5 {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if b, _ = tt.AccessByRole(ui.RoleButton, "放大窗口"); b.Focused {
				break
			}
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleButton, "还原大小"); !big || !ok {
			t.Errorf("not enlarged: %v, %v", big, ok)
		}
	}
	if d := body[1] - body[0]; d > 2 || d < 0 {
		t.Errorf("the button makes the title's row %v higher", d)
	}
}
