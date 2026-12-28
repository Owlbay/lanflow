package env_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestNodeName: a name with no room for all of it keeps its start and its
// end, one with room is drawn as OneLine draws it, and enlarged text that may
// wrap is whole.
func TestNodeName(t *testing.T) {
	type drawn struct {
		pix []uint8
		cut bool
		box ui.Rect
	}
	draw := func(scale, room float32, build func(c *ui.Context) ui.Element) drawn {
		var el ui.Element
		var d drawn
		tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
			ui.Column(c).Width(room).AlignItems(ui.Start).Children(func() {
				el = build(c).MaxWidthPercent(100)
				d.cut, d.box = el.Truncated(), el.LayoutBounds()
			})
		}), 1400, 400)
		tt.SetPreferences(ui.Preferences{TextScale: scale})
		tt.Frame()
		tt.Frame()
		d.pix = tt.Image().Pix
		return d
	}
	for _, name := range []func(first, last string) string{
		func(first, last string) string {
			return first + "加坡 高级专线 流媒体解锁 原生住宅 低延迟 0" + last
		},
		func(first, last string) string { return first + "ingapore Premium IEPL Streaming Residential 0" + last },
		func(first, last string) string {
			return "🇸🇬 " + first + "ingapore 专线 👨‍👩‍👧 解锁 倍率 x3.0 | Premium 0" + last
		},
	} {
		for _, scale := range []float32{1, 2} {
			// Room for the start up to the letter that differs, and as much
			// at the end, whatever the font: a flag alone may take half.
			narrow := float32(160)
			frame(env.FormPhone, false, ui.Preferences{TextScale: scale}, func(c *ui.Context) {
				size, weight := env.TextStyle(c, env.TextBody)
				start, _, _ := strings.Cut(name("S", "2"), "S")
				w, _ := c.MeasureText(0, ui.Span{Text: start + "S", Size: size, Weight: weight})
				mark, _ := c.MeasureText(0, ui.Span{Text: "…", Size: size, Weight: weight})
				narrow = max(narrow, 2*w+mark+1)
			})
			cut := func(s string) drawn {
				return draw(scale, narrow, func(c *ui.Context) ui.Element {
					return env.NodeName(c, env.Text(c, env.TextBody, s).SingleLine())
				})
			}
			a := cut(name("S", "2"))
			if !a.cut || a.box.W > narrow+0.5 {
				t.Fatalf("%q at %v is not cut: %+v", name("S", "2"), scale, a.box)
			}
			if slices.Equal(a.pix, cut(name("S", "3")).pix) {
				t.Errorf("%q at %v: 02 and 03 look the same", name("S", "2"), scale)
			}
			if slices.Equal(a.pix, cut(name("M", "2")).pix) {
				t.Errorf("%q at %v: its start does not show", name("S", "2"), scale)
			}
			for _, room := range []float32{narrow, 1390} {
				named := draw(scale, room, func(c *ui.Context) ui.Element { return env.NodeName(c, env.Text(c, env.TextBody, name("S", "2"))) })
				plain := draw(scale, room, func(c *ui.Context) ui.Element { return env.OneLine(c, env.Text(c, env.TextBody, name("S", "2"))) })
				if room == narrow && scale == 1 {
					continue // cut above
				}
				if named.cut || !slices.Equal(named.pix, plain.pix) {
					t.Errorf("%q at %v in %v: cut %v, or not as OneLine draws it", name("S", "2"), scale, room, named.cut)
				}
			}
		}
	}
}

// TestCutMiddle: what is cut keeps its start and its end, and characters of
// several code points, as flags, are kept or left out whole.
func TestCutMiddle(t *testing.T) {
	upTo := func(n int) func(string) bool {
		return func(s string) bool { return utf8.RuneCountInString(s) <= n }
	}
	const flags, accents, family = "🇭🇰🇯🇵🇸🇬🇺🇸🇹🇼🇬🇧", "e\u0301a\u0308o\u0302u\u0308n\u0303c\u0327", "👨‍👩‍👧👨‍👩‍👦👩‍👩‍👧"
	for _, x := range []struct {
		s    string
		n    int
		want string
	}{
		{"香港 01", 5, "香港 01"},
		{"", 3, ""},
		{"新加坡 高级专线 流媒体解锁 02", 9, "新加坡…解锁 02"},
		{"Singapore Premium IEPL 02", 12, "Singa…EPL 02"},
		{"🇸🇬 新加坡 高级专线 02", 8, "🇸🇬 新…02"},
		{flags, 6, "🇭🇰…🇬🇧"}, // room for a rune more, not for a flag
		{flags, 5, "🇭🇰…🇬🇧"},
		{flags, 4, "…🇬🇧"},
		{accents, 6, "e\u0301…c\u0327"},
		{family, 12, "👨‍👩‍👧…👩‍👩‍👧"},
		{"香港 01", 1, "…"},
	} {
		if got := env.CutMiddle(x.s, upTo(x.n)); got != x.want {
			t.Errorf("%q in %d is %q, want %q", x.s, x.n, got, x.want)
		}
	}
	// Where the … alone makes room, as for a line to end after it, it is not put
	// in for nothing.
	if got := env.CutMiddle("abc.def", func(s string) bool { return s != "abc.def" }); got != "abc…def" {
		t.Errorf("nothing is left out of %q", got)
	}
	// In any room.
	for n := 1; n < 13; n++ {
		got := env.CutMiddle(flags, upTo(n))
		if n >= utf8.RuneCountInString(flags) {
			continue
		}
		head, tail, ok := strings.Cut(got, "…")
		if !ok || len(head)%8 != 0 || len(tail)%8 != 0 || !strings.HasPrefix(flags, head) || !strings.HasSuffix(flags, tail) {
			t.Errorf("in %d a flag is taken apart: %q", n, got)
		}
	}
}

// TestFitNodeName: a title gets smaller, a step at a time, before it loses its
// middle, and never less than the smallest. Enlarged text wraps before, into two
// lines as close as its size asks.
func TestFitNodeName(t *testing.T) {
	const room, line = 200, 1.25
	for _, scale := range []float32{1, 1.5} {
		// What is drawn of a title, and whether it is cut.
		draw := func(build func(c *ui.Context) ui.Element) (pix []uint8, cut bool) {
			view := func(c *ui.Context) {
				ui.Column(c).Width(room).AlignItems(ui.Start).Children(func() {
					el := build(c).MaxWidthPercent(100)
					cut = el.Truncated()
				})
			}
			tt := frame(env.FormDesktop, false, ui.Preferences{TextScale: scale}, view)
			tt.Frame()
			return tt.Image().Pix, cut
		}
		sizes := map[float32]bool{}
		var most, least float32
		for n := 4; n < 40; n++ {
			name := strings.Repeat("n", n)
			var want, wide, high float32
			plain, _ := draw(func(c *ui.Context) ui.Element {
				size, weight := env.TextStyle(c, env.TextHero)
				low, _ := env.TextStyle(c, env.TextDialog)
				most, least = size, low
				for want = size; ; want -= scale { // the largest it fits at
					want = max(want, low)
					var h float32
					wide, h = c.MeasureText(0, ui.Span{Text: name, Size: want, Weight: weight})
					high = max(high, h) // what the font takes, at the size it begins with
					if wide <= room || want == low {
						break
					}
				}
				el := env.NodeName(c, ui.Text(c, name).FontSize(want).FontWeight(weight))
				if scale > 1 && wide > room {
					return el.LineHeight(line).MaxLines(2)
				}
				return el.FixedLineHeight(max(size*line, high))
			})
			sizes[want] = true
			got, cut := draw(func(c *ui.Context) ui.Element {
				return env.FitNodeName(c, env.TextHero, env.TextDialog, room, line, name)
			})
			if !slices.Equal(got, plain) {
				t.Errorf("at %v, %d letters are not drawn at %v", scale, n, want)
			}
			has := float32(room)
			if scale > 1 { // on two lines, each with room left for less than a letter
				has = 2*room - 30
			}
			if cut && wide <= has || !cut && wide > has+30 {
				t.Errorf("at %v, %d letters %.0f wide at %v: cut %v", scale, n, wide, want, cut)
			}
		}
		if !sizes[most] || !sizes[least] || len(sizes) < 5 {
			t.Errorf("at %v the sizes seen are %v, from %v to %v", scale, sizes, most, least)
		}
	}
}
