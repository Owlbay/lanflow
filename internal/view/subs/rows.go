package subs

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// The rows of this page's dialogs that env's (env/rows.go) are not.

// tapRow is an env.RowOf that is one thing to press, all of it.
func tapRow(c *ui.Context, label string) ui.Element {
	hover := env.Tokens(c).Hover
	row := env.Clickable(env.RowOf(c, label), label).FocusRingOffset(-4).KeepFocus()
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if row.Valid() && (row.Hovered() || row.Pressed()) {
			p.Fill(r, hover, 0)
		}
	})
	return row
}

// foldRow is the row label that shows the rows the page builds after it, and
// takes them away: *open is whether they show.
func foldRow(c *ui.Context, label string, open *bool) {
	row := tapRow(c, label)
	if row.Clicked() {
		*open = !*open
	}
	turned := float32(90) // the chevron points right by itself
	if *open {
		turned = -90
	}
	row.Expanded(*open).Children(func() {
		env.Text(c, env.TextBody, label).Grow(1).Shrink(1).MinWidth(0)
		ui.Icon(c, env.Icon("chevron")).Size(12, 12).Shrink(0).Rotate(turned).TextColor(env.Tokens(c).Muted)
	})
}

// pickItems are the choices of a list whose values are what it shows.
func pickItems(labels []string) []env.PickItem {
	items := make([]env.PickItem, len(labels))
	for i, l := range labels {
		items[i].Label = l
	}
	return items
}

// pickRow is a row whose list to search has options, of which *value is one.
func pickRow(c *ui.Context, label string, value *string, options []string) ui.Element {
	return env.RowChoice(c, env.RowChoiceOptions{Label: label, Value: *value,
		Pick: &env.PickOptions{Title: label, Items: pickItems(options), Value: value}})
}

// pickButton is env.Select with a list to search in place of a menu: there are
// more options than one is for, or who knows how many.
func pickButton(c *ui.Context, label string, value *string, options []string) ui.Element {
	b := env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Chevron: true, Label: *value}).Label(label).Value(*value)
	return env.Pick(c, b, env.PickOptions{Title: label, Items: pickItems(options), Value: value})
}

// blank reports whether a field holds nothing.
func blank(s string) bool { return strings.TrimSpace(s) == "" }
