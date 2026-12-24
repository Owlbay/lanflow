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
// what the find bar finds; comments, line numbers and the signs of a diff also
// on the tint of the words changed in it.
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

func codeTheme(k *TokenSet, dark bool) *editor.Theme {
	comment, unfocused := k.Nav, float32(fadeUnfocused)
	ct := &editor.Theme{
		Background: k.Card, Text: k.Text,
		LineNumber: k.Placeholder, ActiveLineNumber: k.Text, // the first is also an empty editor's text
		ActiveLine: k.Hover, Occurrence: k.Hover, MatchingBracket: k.Muted,
		Error: k.Bad, Warning: k.Warn, Info: k.Main, Hint: k.Muted,
		Added: k.OkText, Deleted: k.BadText, Modified: k.Main,
	}
	if dark {
		// The tints of a diff are stronger in the dark.
		ct.Background, comment, unfocused = k.Bg, comment.Mix(k.Text, fadeComment), fadeUnfocusedDk
	}
	// What is found keeps its token's color, so the grounds are fainter than
	// Mark, and opaque, over the active line. Over them come Occurrence and, on
	// the current match while the find bar has the focus, InactiveSelection.
	ct.Match, ct.CurrentMatch = k.Mark.Alpha(fadeFound).Over(ct.Background), k.AccentSoft
	ct.InactiveSelection = k.Accent.Alpha(unfocused)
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
	paint(k.OkText, editor.TokenInserted)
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
	return markdown.View(c, src, &markdown.Options{OnLink: onLink, Theme: &markdown.Theme{
		Link: k.AccentText, Mark: k.Mark, Checkbox: k.Accent, CodeColors: CodeTheme(c),
		Alerts: [5]ui.Color{k.AccentText, k.OkText, k.Up, k.WarnText, k.BadText},
	}})
}
