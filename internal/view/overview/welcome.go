// The first run (specs/ui-redesign §9.2): without a subscription 概览 is this
// one screen, the ways to import one, on every form. The import starts the
// core, and the guide goes on from there (guide.go).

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
	was := w.on
	w.on = !st.HasSubscriptions || w.on && p.importing(st) && st.CurrentSubscription == ""
	if !w.on {
		w.err = ""
		if was && st.CurrentSubscription != "" {
			p.beginGuide()
		}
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

// welcomeView draws the first-run screen. The import dialog that the user left
// comes back with back, what enterLink opened it with: the button they opened
// it by has the focus again.
func (p *Page) welcomeView(c *ui.Context, st model.Status, back string) {
	k, w := env.Tokens(c), &p.welcome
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

	p.stepScreen(c, "welcome", func(wide float32) {
		p.stepHead(c, guideImport, i18n.T("导入订阅"), wide)
		switch {
		case w.from == notImporting && st.ImportPhase != "": // started elsewhere, by none of these buttons
			stepText(c, stage).TextColor(k.Muted).Role(ui.RoleStatus)
		case w.err != "":
			stepText(c, w.err).TextColor(k.BadText).Role(ui.RoleAlert).Selectable()
		default:
			stepText(c, i18n.T("先复制机场提供的订阅链接")).TextColor(k.Muted)
		}
		p.stepButtons(c, func() {
			button(fromClipboard, env.ImportNoLink, env.Btn{Kind: env.Primary, Icon: "copy", Label: i18n.T("从剪贴板导入"), OnClick: func() { p.importClipboard(c) }})
			button(notImporting, env.ImportFirst, env.Btn{Kind: env.Secondary, Icon: "link", Label: i18n.T("输入链接…"), OnClick: func() { p.enterLink(env.ImportFirst) }})
			button(fromFile, "", env.Btn{Kind: env.Secondary, Icon: "doc", Label: i18n.T("选择文件…"), OnClick: p.importFile})
		})
	})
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
		return subs.ImportLink(p.e, subs.Link{URL: link, Use: true})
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
				r, err := subs.ImportFile(p.e, path, !p.e.API.Status().HasSubscriptions)
				p.e.UsedTemp(path, err)
				return r, err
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
	w.err = ""
	p.e.FlushUndo()
	var r subs.Imported
	p.e.WithKey(env.KeyWork{Name: "import-first", Do: func() (err error) {
		r, err = job()
		return err
	}, Busy: func(on bool) {
		w.from = notImporting
		if on {
			w.from = from
		}
	}, Done: func(err error) {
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
			p.e.Failed(i18n.T("订阅没有导入"), err)
		case r.StartErr != nil:
			p.e.Note(r.NotStarted())
		case r.Started:
			p.e.Toast(i18n.T("已导入并启动"), false)
		case p.e.Unseen(env.Subs):
			p.e.Toast(i18n.T("订阅已导入"), false)
		}
	}})
}
