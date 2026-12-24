package env

import "github.com/egoist/mygo/ui"

// SearchBoxMin is the narrowest a search field gets; a header with less room
// than that shows its icon alone.
const SearchBoxMin = 160

// SearchBox is a search field editing *value, with a button that clears it
// once something is typed, as Esc does. Changed reports an edit. On a card,
// give it Track's ground and NoShadow.
func SearchBox(c *ui.Context, value *string, placeholder string) ui.Element {
	k, s := Tokens(c), Sizes(c)
	size, _ := TextStyle(c, TextBody)
	f := ui.SearchField(c, value).Placeholder(placeholder).Label(placeholder).FontSize(size).
		MinHeight(s.Control).MinWidth(SearchBoxMin).Padding(4, 14).Gap(8).Radius(RadiusFull).
		Border(0, ui.Transparent).Background(k.Card)
	Elevate(c, f, ElevButton)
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
	var muted ui.Color
	f.Draw(func(p *ui.Painter, _ ui.Rect) {
		t = p.Theme()
		muted, t.TextMuted = t.TextMuted, k.Placeholder
	})
	return f.DrawOver(func(p *ui.Painter, r ui.Rect) {
		t.TextMuted = muted
		edge(p, r)
	})
}

// fieldRing rings a field that has the focus, or, wrong, holds what cannot
// be used.
func fieldRing(f ui.Element, k *TokenSet, radius float32, wrong bool) ui.Element {
	return f.DrawOver(fieldEdge(f, k, radius, wrong))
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
		in = Typed(c, ui.TextInput(c, value)).FontSize(size).MinHeight(s.Field).Padding(4, 14).Radius(s.FieldRadius).
			Border(0, ui.Transparent).Background(k.Track).PlaceholderColor(k.Placeholder).Error(err)
		fieldRing(in, k, s.FieldRadius, err != "")
		if err != "" {
			says = ui.Row(c).Gap(6).AlignItems(ui.Center).TextColor(k.BadText).Children(func() {
				drawIcon(c, "warn", s.IconInline)
				Text(c, TextCaption, err).Shrink(1).Role(ui.RoleAlert)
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

// AddressKeys gives in, a field for a URL, the on-screen keyboard for one;
// nothing corrects what is typed.
func AddressKeys(in ui.Element) ui.Element {
	return in.Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}
