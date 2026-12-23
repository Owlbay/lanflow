package probe

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The result tables on a phone (env.Env.Phone) are lists of two-line rows
// in a rounded box that scrolls: what the desktop's columns say, read
// down rather than across.

// phoneBox is the rounded group of rows a phone's result list draws in,
// scrolling when it is longer than the screen.
func phoneBox(c *ui.Context, t *ui.Theme, key, label string, rows func()) {
	ui.Scroll(c.Key(key)).Grow(1).Basis(0).Children(func() {
		col := ui.Column(c).Shrink(0).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Dividers(1, t.Border).Label(label)
		if env.Material() {
			col.Radius(16).Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))).Dividers(0.5, env.MaterialDividerColor(t))
		}
		col.Children(rows)
	})
}

// phoneUnlock lists the 解锁检测 results: the service and its verdict, the
// region, time and note under them.
func (p *Page) phoneUnlock(c *ui.Context, t *ui.Theme, rows []model.UnlockResult) {
	phoneBox(c, t, "unlock", i18n.T("解锁检测"), func() {
		for _, r := range rows {
			ui.Column(c.Key(r.Service)).Gap(3).MinHeight(env.TouchSize).Padding(8, 14).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T(r.Service)).FontSize(13).SingleLine().Shrink(1)
					ui.Spacer(c)
					p.statusCell(c, t, r)
				})
				sub := countryText(r.Region)
				if r.Millis > 0 {
					sub += " · " + fmt.Sprintf("%d ms", r.Millis)
				}
				if note := unlockNote(r); note != "" {
					sub += " · " + note
				}
				ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).Selectable()
			})
		}
	})
}
