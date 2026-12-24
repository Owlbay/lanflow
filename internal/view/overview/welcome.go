// The first run (specs/ui-redesign §9.2): without a subscription 概览 is this
// one screen, the ways to import one, on every form. The import starts the
// core, and 概览 takes over to tell how that goes.

package overview

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/subs"
)

// importSource is the button an import was started with.
type importSource uint8

const (
	notImporting importSource = iota
	fromClipboard
	fromFile
)

// welcome is the state of the first-run screen; UI thread only.
type welcome struct {
	on      bool         // it showed in the last build, in place of 概览
	from    importSource // the import under way that was started here
	picking bool         // the system's file dialog is open
	err     string       // why the last import failed
	seen    *byte        // the mark of 概览 on the screen, nil while another page shows (markSeen)
	// pickFile has the user choose a file; nil is subs.PickFile, tests set
	// another.
	pickFile func() (string, bool)
}

// welcoming reports whether the first-run screen shows in place of 概览. The
// service lists the first subscription before it has checked it, and takes it
// out again when it is no good: until it is in use, the screen stays.
func (p *Page) welcoming(st model.Status) bool {
	w := &p.welcome
	w.on = !st.HasSubscriptions || w.on && p.importing(st) && st.CurrentSubscription == ""
	if !w.on {
		w.err = ""
	}
	return w.on
}

// importing reports whether an import is under way, wherever it was started.
func (p *Page) importing(st model.Status) bool {
	return p.welcome.from != notImporting || st.ImportPhase != ""
}

// markSeen notes that the page is on the screen, until a frame goes without it.
func (p *Page) markSeen(c *ui.Context) {
	w := &p.welcome
	mark := ui.Box(c.Key("seen")).Absolute().Size(0, 0).AccessHidden(true)
	// A mark of its own for each element: when the page moves into another
	// layout, the old one goes after the new one came.
	id := ui.Local(mark, "id", func() byte { return 0 })
	w.seen = id
	mark.OnUnmount(func() {
		if w.seen == id {
			w.seen = nil
		}
	})
}

// The first-run screen.
const (
	welcomeTile    = 72 // the square with the icon
	welcomeIcon    = 32
	welcomeButtons = 220 // the least width of the buttons, but on a phone
	welcomeText    = 420 // the widest a line of text gets
	welcomePad     = 24
)

// welcomeView draws the first-run screen. The import dialog that the user left
// comes back with back, what enterLink opened it with: the button they opened
// it by has the focus again.
func (p *Page) welcomeView(c *ui.Context, st model.Status, back string) {
	k, z, w := env.Tokens(c), env.Sizes(c), &p.welcome
	phone := env.PhoneUI && p.e.Phone
	stage := i18n.T("正在下载…")
	if w.from == fromFile || st.ImportPhase == model.ImportValidating {
		stage = i18n.T("正在校验…")
	}
	taken := w.picking || p.importing(st)
	button := func(src importSource, opens string, b env.Btn) {
		if taken && src != notImporting && src == w.from {
			b.Busy, b.Label = true, stage
		} else {
			b.Disabled = taken
		}
		el := env.Button(c, b)
		if opens != "" && opens == back {
			el.Focus()
		}
	}

	var sc ui.Element
	if phone {
		sc = p.e.Scroll(c, env.Overview)
	} else {
		sc = ui.Scroll(c.Key("welcome"))
	}
	sc.Grow(1).Shrink(1).MinHeight(0)
	room, wide := sc.Bounds().H, sc.Bounds().W-2*welcomePad // in the middle of it, or scrolled
	if room == 0 {                                          // the first frame
		c.Invalidate()
	}
	if phone {
		room -= env.BarRoom(c)
	} else { // a tablet's page runs on under the home indicator
		_, _, bottom, _ := c.SafeArea()
		room -= bottom
	}
	sc.Children(func() {
		ui.Column(c).MinHeight(max(0, room)).Shrink(0).Center().Padding(welcomePad).Children(func() {
			ui.Row(c).Center().Size(welcomeTile, welcomeTile).Shrink(0).Radius(z.CardRadius).Background(k.AccentSoft).TextColor(k.AccentText).
				AccessHidden(true).Children(func() { p.e.Kit.Icon(c, "subs", welcomeIcon) })
			title := i18n.T("导入订阅")
			env.Text(c, env.TextTitle, title).FontSize(titleSize(c, title, wide)).TextAlign(ui.Center).Margin(24, 0, 0, 0).Role(ui.RoleHeading).Level(2)
			switch {
			case w.from == notImporting && st.ImportPhase != "": // started elsewhere, by none of these buttons
				env.Text(c, env.TextBody, stage).TextColor(k.Muted).TextAlign(ui.Center).MaxWidth(welcomeText).Margin(8, 0, 0, 0).
					Role(ui.RoleStatus)
			case w.err != "":
				env.Text(c, env.TextBody, w.err).TextColor(k.BadText).TextAlign(ui.Center).MaxWidth(welcomeText).Margin(8, 0, 0, 0).
					Role(ui.RoleAlert).Selectable()
			default:
				env.Text(c, env.TextBody, i18n.T("先复制机场提供的订阅链接")).TextColor(k.Muted).TextAlign(ui.Center).MaxWidth(welcomeText).Margin(8, 0, 0, 0)
			}
			col := ui.Column(c).Gap(10).Margin(24, 0, 0, 0).MaxWidthPercent(100)
			if phone {
				col.FillWidth()
			} else {
				col.MinWidth(welcomeButtons)
			}
			col.Children(func() {
				button(fromClipboard, env.ImportNoLink, env.Btn{Kind: env.Primary, Icon: "copy", Label: i18n.T("从剪贴板导入"), OnClick: func() { p.importClipboard(c) }})
				button(notImporting, env.ImportFirst, env.Btn{Kind: env.Secondary, Icon: "link", Label: i18n.T("输入链接…"), OnClick: func() { p.enterLink(env.ImportFirst) }})
				button(fromFile, "", env.Btn{Kind: env.Secondary, Icon: "doc", Label: i18n.T("选择文件…"), OnClick: p.importFile})
			})
		})
	})
	if env.FormOf(c) == env.FormDesktop {
		// There is no header to drag the window by.
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Height(z.Control + z.PagePad).DragWindow()
	}
}

// titleSize is the size of the title in lines wide points long: smaller where
// the system enlarges text and a word would not fit in one, though never under
// the usual size.
func titleSize(c *ui.Context, title string, wide float32) float32 {
	size, weight := env.TextStyle(c, env.TextTitle)
	usual := size / env.TextScale(c)
	// Again, as the letters of a smaller font are not narrower in proportion.
	for range 3 {
		var widest float32
		for word := range strings.FieldsSeq(title) {
			w, _ := c.MeasureText(0, ui.Span{Text: word, Size: size, Weight: weight})
			widest = max(widest, w)
		}
		if widest <= wide || size <= usual {
			break
		}
		size = max(usual, size*(wide-0.5)/widest)
	}
	return size
}

// importClipboard imports the link on the clipboard. Without one there, the
// dialog asks for it.
func (p *Page) importClipboard(c *ui.Context) {
	if p.welcome.picking || p.importing(p.e.API.Status()) {
		return
	}
	link := strings.TrimSpace(c.ReadClipboard())
	if subs.CheckLink(link) != nil {
		p.enterLink(env.ImportNoLink)
		return
	}
	p.importFirst(fromClipboard, func() (subs.Imported, error) {
		return subs.ImportLink(p.e.API, subs.Link{URL: link, Use: true})
	})
}

// enterLink opens the import dialog of 订阅, with env.ImportFirst or
// env.ImportNoLink. When the user leaves it, 概览 gets the same arg.
func (p *Page) enterLink(arg string) {
	p.welcome.err = ""
	p.e.Navigate(env.Subs, arg)
}

// importFile has the user choose a YAML file and imports it.
func (p *Page) importFile() {
	w := &p.welcome
	if w.picking || p.importing(p.e.API.Status()) {
		return
	}
	w.picking = true
	pick := w.pickFile
	if pick == nil {
		pick = subs.PickFile
	}
	do := func() {
		path, ok := pick()
		p.e.OnUI(func() {
			w.picking = false
			if !ok {
				return
			}
			// Even while an import started elsewhere runs: the user has
			// chosen the file.
			p.importFirst(fromFile, func() (subs.Imported, error) {
				return subs.ImportFile(p.e.API, path, !p.e.API.Status().HasSubscriptions)
			})
		})
	}
	if p.e.Go == nil {
		do()
		return
	}
	p.e.Go(do)
}

// importFirst runs an import of the first subscription. Why it failed shows on
// this screen; of one that is in, 概览 shows the rest. A notification tells
// either where the screen does not: the user is on another page, or a
// subscription that came from elsewhere meanwhile is in use.
func (p *Page) importFirst(from importSource, job func() (subs.Imported, error)) {
	w := &p.welcome
	w.from, w.err = from, ""
	p.e.FlushUndo()
	var r subs.Imported
	p.e.Then(func() (err error) {
		r, err = job()
		return err
	}, func(err error) {
		w.from = notImporting
		if err != nil {
			w.err = err.Error()
		}
		st := p.e.API.Status()
		told := !st.HasSubscriptions
		if err == nil {
			told = st.CurrentSubscription == r.Sub.ID
		}
		switch {
		case w.seen != nil && told:
		case err != nil:
			p.e.Toast(err.Error(), true)
		case r.StartErr != nil:
			p.e.Toast(r.StartMessage(), true)
		case r.Started:
			p.e.Toast(i18n.T("已导入并启动"), false)
		default:
			p.e.Toast(i18n.T("订阅已导入"), false)
		}
	})
}
