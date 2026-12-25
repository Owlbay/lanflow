// The disclaimer of the first run: until the user agrees to it, it is all the
// window shows, on every form. Nothing under it is built, so that whatever else
// a first run has to say (the welcome screen) comes after it.

package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/disclaimer"
	"lanflow/internal/view/env"
)

// consentGate is the state of the disclaimer; UI thread only.
type consentGate struct {
	due  bool // the user has not agreed to this version of it yet
	read bool // the checkbox
	busy bool // the answer is being saved
	err  string
	text ui.ScrollState
	more bool   // there is more of the text further down
	quit func() // leaves Lanflow; tests set another
}

const (
	disclaimerWidth = 640 // the widest a line of it gets, with the card around
	disclaimerTop   = 48  // the room for the window's buttons
)

// disclaimerView draws the disclaimer in place of the window's content.
// Notices and toasts stay queued until it is gone; confirmations show, as
// quitting may ask one.
func (s *Shell) disclaimerView(c *ui.Context) {
	s.runPending()
	k, z, g := env.Tokens(c), env.Sizes(c), &s.gate
	phone := s.form == env.FormPhone
	desktop := s.form == env.FormDesktop

	root := ui.Column(c.Key("disclaimer")).Fill().AlignItems(ui.Center).Background(k.Bg).Padding(z.PagePad)
	if desktop {
		root.Padding(disclaimerTop, z.PagePad, z.PagePad, z.PagePad)
	}
	root.Children(func() {
		ui.Column(c).FillWidth().MaxWidth(disclaimerWidth).Grow(1).Basis(0).MinHeight(0).Gap(16).Children(func() {
			title := i18n.T("免责声明")
			size, weight := env.TextStyle(c, env.TextTitle)
			w, _ := c.Size()
			env.Text(c, env.TextTitle, title).FontSize(env.FitText(c, size, weight, min(w-2*z.PagePad, disclaimerWidth), title)).
				Shrink(0).Role(ui.RoleHeading).Level(1)
			env.Card(c).Shrink(1).MinHeight(0).Clip().Children(func() {
				ui.Scroll(c.Key("text")).TrackScroll(&g.text).Shrink(1).MinHeight(0).Padding(z.CardPadWide).Children(func() {
					ui.Column(c).Gap(16).Shrink(0).Children(func() {
						env.Text(c, env.TextBody, i18n.T("使用 Lanflow 前请先阅读。如果不同意，请不要使用。"))
						disclaimer.Text(c)
					})
				})
			})
			if g.err != "" {
				env.ErrorText(c, g.err).Shrink(0)
			}
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Shrink(0).Children(func() {
				env.Checkbox(c, &g.read, i18n.T("我已阅读并理解以上内容")).MaxWidthPercent(100)
				if g.more { // the end of a section can look like the end of it all
					env.Text(c, env.TextCaption, i18n.T("向下滚动查看其余内容")).TextColor(k.Muted)
				}
			})
			row := ui.Row(c).Gap(8).Wrap().Justify(ui.End).Shrink(0)
			row.Children(func() {
				// The system ends a phone's apps, they cannot quit.
				if !s.opts.Mobile {
					env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("不同意并退出"), Disabled: g.busy, OnClick: g.quit})
				}
				yes := env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("同意并继续"), Busy: g.busy, Disabled: g.busy || !g.read, OnClick: s.acceptDisclaimer})
				if phone {
					yes.Grow(1).Justify(ui.Center)
				}
			})
		})
	})
	if desktop { // there is no header to drag the window by
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Height(disclaimerTop).DragWindow()
	}
	s.confirmDialog(c)
	if more := g.text.Y < g.text.MaxY-1; more != g.more { // known once laid out
		g.more = more
		c.Invalidate()
	}
}

// acceptDisclaimer remembers that the user agreed, then lets them in. When
// that cannot be saved it stays, and says why.
func (s *Shell) acceptDisclaimer() {
	g := &s.gate
	if g.busy || !g.read {
		return
	}
	g.busy, g.err = true, ""
	s.runThen(func() error {
		return s.api.UpdateUIState(func(u *model.UIState) { u.DisclaimerAccepted = model.DisclaimerVersion })
	}, func(err error) {
		g.busy = false
		if err != nil {
			g.err = err.Error()
			return
		}
		g.due = false
	})
}
