package env

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// CodeTheme returns the colors of code in the theme around, for the Theme of
// an editor.State or an editor.DiffState, which takes it in every build, and
// for code drawn otherwise. It is read only, and the same as long as the theme
// is. Texts are at 4.5:1 on Background, on the tint of a line of a diff and on
// what the find bar finds, and wherever they are selected; comments, line
// numbers and the signs of a diff also on the tint of the words changed in it.
func CodeTheme(c *ui.Context) *editor.Theme {
	type key struct{}
	type made struct {
		of *TokenSet
		ct *editor.Theme
	}
	k := Tokens(c)
	m := ui.Local(c.Root(), key{}, func() made { return made{} })
	if m.of != k {
		*m = made{k, codeTheme(k, c.Theme().Dark)}
	}
	return m.ct
}

// CodeFrame is the framed box editor is built into, with room over the first
// line and under the last on the ground of code. An editor paints its ground
// over a line of its own, so it has none.
func CodeFrame(c *ui.Context, editor func()) ui.Element {
	return Frame(c, ui.Column(c)).FillWidth().Padding(8, 0).Background(CodeTheme(c).Background).Clip().Children(editor)
}

func codeTheme(k *TokenSet, dark bool) *editor.Theme {
	comment, inserted := k.Nav, k.OkText.Mix(k.Text, fadeInserted)
	ct := &editor.Theme{
		Background: k.Card, Text: k.Text,
		LineNumber: k.Placeholder, ActiveLineNumber: k.Text, // the first is also an empty editor's text
		ActiveLine: k.Hover, Occurrence: k.Hover, MatchingBracket: k.Muted,
		Error: k.Bad, Warning: k.Warn, Info: k.Main, Hint: k.Muted,
		Added: k.OkText, Deleted: k.BadText, Modified: k.Main,
	}
	if dark {
		// The tints of a diff are stronger in the dark.
		ct.Background, comment, inserted = k.Bg, comment.Mix(k.Text, fadeComment), k.OkText
	}
	// What is found keeps its token's color, so the grounds are fainter than
	// Mark, and opaque, over the active line. Over them comes Occurrence.
	ct.Match, ct.CurrentMatch = k.Mark.Alpha(fadeFound).Over(ct.Background), k.AccentSoft
	// Opaque too: over the tint of a changed word or of what is found, a
	// translucent one would leave too little contrast.
	ct.Selection = k.Selection.Over(ct.Background)
	ct.InactiveSelection = k.Accent.Alpha(k.unfocused).Over(ct.Background)
	for kind := range ct.Tokens {
		ct.Tokens[kind].Color = k.Text
	}
	paint := func(col ui.Color, kinds ...editor.TokenKind) {
		for _, kind := range kinds {
			ct.Tokens[kind].Color = col
		}
	}
	paint(comment, editor.TokenComment, editor.TokenOperator)
	paint(k.AccentText, editor.TokenProperty, editor.TokenAttribute, editor.TokenTag, editor.TokenFunction, editor.TokenHeading, editor.TokenLink)
	paint(k.Up, editor.TokenKeyword, editor.TokenConstant, editor.TokenNumber, editor.TokenEscape, editor.TokenMeta)
	paint(k.WarnText, editor.TokenString, editor.TokenRegexp, editor.TokenCode, editor.TokenType)
	paint(inserted, editor.TokenInserted)
	paint(k.BadText, editor.TokenDeleted, editor.TokenInvalid)
	ct.Tokens[editor.TokenEmphasis].Italic = true
	ct.Tokens[editor.TokenHeading].Bold = true
	ct.Tokens[editor.TokenStrong].Bold = true
	return ct
}

// Markdown shows src in the theme's colors. onLink gets the address of a link
// that is clicked. Images are not loaded, their descriptions show instead.
func Markdown(c *ui.Context, src string, onLink func(url string)) ui.Element {
	k := Tokens(c)
	// A heading is at most a section's title: what shows Markdown has a title
	// of its own, which none is to outdo.
	def := markdown.DefaultTheme(c.Theme())
	section, weight := TextStyle(c, TextSection)
	headings := def.Headings
	for i := range headings {
		headings[i].Size = min(headings[i].Size, section/def.FontSize)
		headings[i].Weight = weight
	}
	return markdown.View(c, src, &markdown.Options{OnLink: onLink, Theme: &markdown.Theme{
		Headings: headings,
		Link:     k.AccentText, Mark: k.Mark, Checkbox: k.Accent, CodeColors: CodeTheme(c),
		Alerts: [5]ui.Color{k.AccentText, k.OkText, k.Up, k.WarnText, k.BadText},
	}})
}
