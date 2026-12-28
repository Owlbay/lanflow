package env

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// SearchBoxMin is the narrowest a search field gets; a header with less room
// than that shows its icon alone.
const SearchBoxMin = 160

// SearchBox is a search field editing *value, with a button that clears it
// once something is typed, as Esc does. Changed reports an edit. On a card,
// give it Track's ground and NoShadow.
func SearchBox(c *ui.Context, value *string, placeholder string) ui.Element {
	k, s := Tokens(c), Sizes(c)
	size, _ := TextStyle(c, TextBody)
	// An empty field is as high as its font, which cuts a placeholder whose
	// letters come from a taller one, as Chinese does on Linux.
	_, line := c.MeasureText(0, ui.Span{Text: placeholder, Size: size})
	look := func(f ui.Element) ui.Element {
		f.Placeholder(placeholder).Label(placeholder).FontSize(size).FixedLineHeight(line).
			MinHeight(s.Control).MinWidth(SearchBoxMin).Radius(RadiusFull).Background(k.Card)
		Elevate(c, f, ElevButton)
		return f
	}
	if android {
		return androidSearch(c, look, value)
	}
	f := look(ui.SearchField(c, value)).Padding(4, 14).Gap(8).Border(0, ui.Transparent)
	DropComposed(value)
	if FormOf(c) != FormDesktop && *value != "" {
		// A finger's target over the small button MyGo draws.
		f.Children(func() {
			clearAll := ui.ButtonBase(c.Key("clear")).Absolute().Right(0).Top(0).Bottom(0).Width(TouchSize).
				AccessHidden(true).TabStop(false).KeepFocus()
			if clearAll.Clicked() {
				*value = ""
				f.SetChanged()
			}
		})
	}
	edge := fieldEdge(f, k, RadiusFull, false)
	if k.Placeholder == k.Muted {
		return f.DrawOver(edge)
	}
	// PlaceholderColor does not reach the input inside a SearchField, which
	// paints its placeholder in the theme's TextMuted: that is another while
	// the field is painted. The two callbacks must run in pairs: neither may
	// ask to be painted again by itself (Painter.AnimationFrame).
	var t *ui.Theme
	var saved ui.Theme
	f.Draw(func(p *ui.Painter, _ ui.Rect) {
		t = p.Theme()
		saved = *t
		t.TextMuted = k.Placeholder
	})
	return f.DrawOver(func(p *ui.Painter, r ui.Rect) {
		*t = saved
		edge(p, r)
	})
}

// android says that the keyboards are Android's. A variable for tests.
var android = runtime.GOOS == "android"

// androidSearch is the search field of SearchBox on Android, in the look of
// ui.SearchField, whose own text input is out of reach. Two things of Android's
// keyboards need it:
//
// They compose English too, a word at a time, which is in *value only once it
// is done: nothing would be found while typing. Without suggestions they send
// each letter. An input method that needs to compose, as Pinyin, still does.
//
// And one that was put away comes back only if the field asks. MyGo does not
// after a quick tap where the field scrolls, if it has had the focus all along.
func androidSearch(c *ui.Context, look func(ui.Element) ui.Element, value *string) ui.Element {
	const pad, glass, gap, cross = 14, 15, 8, 16 // as SearchBox and MyGo have them
	k := Tokens(c)
	end := float32(pad)
	if *value != "" {
		end += cross + gap
	}
	// The text is cut at the border, not at the padding: none of it runs under
	// the icon and the button.
	f := look(ui.TextInputBase(c, value)).Search().Autocorrect(false).Capitalize(ui.CapitalizeNone).
		Padding(4, 0).BorderWidth(0, end, 0, pad+glass+gap).BorderColor(ui.Transparent).
		PlaceholderColor(k.Placeholder).
		FocusRing(false).FocusRingOffset(-8) // fieldEdge is on the edge: as it comes into view it needs no room
	DropComposed(value)
	askKeyboard(c, f)
	if *value != "" {
		// A finger's target around the small button that shows. An input holds
		// no other elements, so it lies over it.
		type key struct{ field uint64 }
		clearAll := ui.ButtonBase(c.Key(key{f.ID()})).AttachTo(f, ui.AnchorRight, ui.AnchorRight).Size(TouchSize, TouchSize).
			Label(i18n.T("清除")).TabStop(false).KeepFocus()
		if clearAll.Clicked() || f.Shortcut(0, ui.KeyEscape) {
			*value = ""
			f.SetChanged()
		}
	}
	edge, clears := fieldEdge(f, k, RadiusFull, false), *value != ""
	return f.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Icon(searchGlass, ui.Rect{X: r.X + pad, Y: r.Y + (r.H-glass)/2, W: glass, H: glass}, k.Muted)
		if clears {
			const arm = cross * 0.3
			box := ui.Rect{X: r.X + r.W - pad - cross, Y: r.Y + (r.H-cross)/2, W: cross, H: cross}
			p.Fill(box, k.Muted.Alpha(fadeClear), cross/2)
			var x ui.Path
			x.MoveTo(box.X+arm, box.Y+arm).LineTo(box.X+cross-arm, box.Y+cross-arm).
				MoveTo(box.X+cross-arm, box.Y+arm).LineTo(box.X+arm, box.Y+cross-arm)
			p.StrokePath(&x, 1.5, k.Bg)
		}
		edge(p, r)
	})
}

// searchGlass is the magnifying glass of ui.SearchField, MingCute's search icon
// (Apache License 2.0, https://github.com/Richard9394/MingCute/blob/main/LICENSE).
var searchGlass = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="2" d="M14.5 14.5L20 20m-4-10a6 6 0 1 1-12 0a6 6 0 0 1 12 0Z"/></svg>`))

// askKeyboard has Android's keyboard come back as f, which has had the focus,
// is tapped. Android shows it for a field of other traits: the two kinds it
// takes turns with are the same keyboard there.
func askKeyboard(c *ui.Context, f ui.Element) {
	type asked struct{ focused, held, other bool }
	s := ui.Local(f, "keyboard", func() asked { return asked{} })
	_, _, bottom, _ := c.SafeArea()
	const bars = 120 // the system's own are far less tall than a keyboard
	if f.Clicked() && s.focused && !s.held && !f.Composing() && bottom < bars {
		s.other = !s.other
	}
	s.focused, s.held = f.Focused(), f.Pressed() // held: MyGo asks for it
	if s.other {
		f.Keyboard(ui.KeyboardSearch)
	}
}

// DropComposed takes out of *value, what a field holds, the narrow spaces an
// input method sets between syllables ("go o"): they stay in what is left as it
// was composed. Call it once the field is built; the fields of a form (Typed)
// and SearchBox do by themselves.
func DropComposed(value *string) { *value = strings.ReplaceAll(*value, composedSpace, "") }

const composedSpace = "\u2006"

// FieldRing draws the edge of f, a field with corners of FieldRadius: around
// one that has the focus, or, wrong, holds what cannot be used, and under
// increased contrast around every one. Input and TextArea have it.
func FieldRing(c *ui.Context, f ui.Element, wrong bool) ui.Element {
	return f.DrawOver(fieldEdge(f, Tokens(c), Sizes(c).FieldRadius, wrong))
}

func fieldEdge(f ui.Element, k *TokenSet, radius float32, wrong bool) func(p *ui.Painter, r ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		radius := min(radius, r.H/2)
		switch {
		case wrong:
			p.Stroke(r, k.Bad, radius, 1.5)
		case f.Valid() && f.FocusWithin():
			p.Stroke(r, k.Accent, radius, 1.5)
		case k.OutlineWidth > 0:
			p.Stroke(r, k.Outline, radius, k.OutlineWidth)
		}
	}
}

// Input is a text field editing *value, as wide as what it is in; it returns
// the field, which takes Label, Placeholder and Password. err, when not "",
// says under it why what it holds cannot be used, and the field's edge turns
// red; the focus stays where it is. A new err comes into view with the
// field, and before it where there is no room for both.
func Input(c *ui.Context, value *string, err string) ui.Element {
	k, s := Tokens(c), Sizes(c)
	size, _ := TextStyle(c, TextBody)
	var in, says ui.Element
	col := ui.Column(c).Gap(6).FillWidth()
	col.Children(func() {
		in = Typed(c, ui.TextInput(c, value), value).FontSize(size).MinHeight(s.Field).Padding(4, 14).Radius(s.FieldRadius).
			Border(0, ui.Transparent).Background(Groove(c)).PlaceholderColor(k.Placeholder).Error(err)
		FieldRing(c, in, err != "")
		if err != "" {
			says = ui.Row(c).Gap(6).AlignItems(ui.Center).TextColor(k.BadText).Children(func() {
				drawIcon(c, "warn", s.IconInline)
				ErrorText(c, err).Shrink(1)
			})
		}
	})
	type shown struct {
		err   string
		tries int
	}
	tries := typingOf(c).tries
	was := ui.Local(col, "err", func() shown {
		if inDialog(c) {
			return shown{tries: tries}
		}
		return shown{err, tries} // a page opens at its top
	})
	if err != "" && *was != (shown{err, tries}) {
		// One after the other: the last stays in view.
		col.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		says.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
	}
	*was = shown{err, tries}
	return in
}

// TextArea is a field of several lines editing *value, with Input's look and
// edges; it takes Lines, Label and Placeholder. mono sets it in the monospaced
// font, smaller. err, when not "", turns its edge red: the caller says why
// under it (ErrorText).
func TextArea(c *ui.Context, value *string, mono bool, err string) ui.Element {
	k, level := Tokens(c), TextBody
	if mono {
		level = TextCaption
	}
	size, _ := TextStyle(c, level)
	in := typed(c, ui.TextArea(c, value), value, false).FontSize(size).Padding(8, 14).Radius(Sizes(c).FieldRadius).
		Border(0, ui.Transparent).Background(Groove(c)).PlaceholderColor(k.Placeholder).Error(err)
	if mono {
		in.Font("monospace")
	}
	return FieldRing(c, in, err != "")
}

// ErrorText says what is wrong: with what a field holds, under it, or with a
// form.
func ErrorText(c *ui.Context, err string) ui.Element {
	return Text(c, TextCaption, err).TextColor(Tokens(c).BadText).Role(ui.RoleAlert)
}

// AddressKeys gives in, a field for a URL, the on-screen keyboard for one;
// nothing corrects what is typed.
func AddressKeys(in ui.Element) ui.Element {
	return in.Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}
