package env

// Copying: the control that did it shows a tick for a moment in place of a
// notification (specs/notifications §2.4). What a menu copies has no control
// left, and says 「已复制」 in a capsule.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// CopyTick is the state of a control that copies, which key tells apart from
// the others: copy puts text on the clipboard, and ticked is true for a moment
// after it.
func CopyTick(c *ui.Context, key string) (ticked bool, copy func(text string)) {
	type of struct{ key string }
	done := ui.Local(c.Root(), of{key}, func() time.Time { return time.Time{} })
	if left := copiedTime - c.Now().Sub(*done); !done.IsZero() && left > 0 {
		ticked = true
		c.After(left)
	}
	return ticked, func(text string) {
		c.WriteClipboard(text)
		*done = c.Now()
		c.Announce(i18n.T("已复制"))
		c.Invalidate()
	}
}

// CopyButton is b as a button that copies what text returns: once it has, a
// tick takes its label's place, in the same width. key is CopyTick's.
func CopyButton(c *ui.Context, key string, b Btn, text func() string) ui.Element {
	ticked, copy := CopyTick(c, key)
	b.OnClick = func() { copy(text()) }
	if !ticked {
		return Button(c.Key(key), b)
	}
	w := buttonWidth(c, b)
	b.Icon, b.IconOnly = "check", true
	return Button(c.Key(key), b).Width(w)
}

// CopyRow is an ActionRow that copies what text returns, with a tick at its end
// once it has. key is CopyTick's.
func CopyRow(c *ui.Context, key, label string, text func() string) ui.Element {
	t, s := Tokens(c), Sizes(c)
	ticked, copy := CopyTick(c, key)
	row := tapRow(c.Key("act:"+label), label).Row().MinHeight(s.SettingRow).Padding(8, 20).Gap(10).
		AlignItems(ui.Center).Justify(ui.Start).OnClick(func() { copy(text()) })
	return row.Children(func() {
		Text(c, TextBodyStrong, label).TextColor(t.AccentText).Grow(1).Shrink(1).MinWidth(0)
		if ticked {
			ui.Box(c).TextColor(t.AccentText).Shrink(0).Children(func() { drawIcon(c, "check", s.Icon) })
		}
	})
}
