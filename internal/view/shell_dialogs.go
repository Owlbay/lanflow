// The shell's dialogs: confirmations, the error detail behind a toast,
// the invalid-config alert and the system-proxy recovery.

package view

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// confirmReq is a pending confirmation dialog.
type confirmReq struct {
	title, body, ok string
	danger          bool
	onOK            func()
	// name is what title has at %s (env.AlertOptions.Name).
	name string
	// discard: it is env.DiscardAlert, of which title and body are.
	discard bool
	// once: a question that is one and the same however often it is asked
	// (退出); "" = every request is its own, even with the same words.
	once string
	// first: it goes before those that wait, and the one that shows.
	first bool
}

// onceQuit is confirmReq.once of AskQuit.
const onceQuit = "quit"

// detailReq is the full text behind a notification's 「查看详情」, or a message's.
type detailReq struct {
	title string // what happened; "" = the text itself has it (detailParts)
	text  string
}

// parts is d's title and what it shows under it, a title of its own whole there
// where it does not fit in room.
func (d *detailReq) parts(room int) (title, body string) {
	switch {
	case d.title == "":
		return detailParts(d.text, room)
	case titleWidth(d.title) > room:
		return d.title, d.whole()
	}
	return d.title, d.text
}

// whole is all that d says.
func (d *detailReq) whole() string {
	return strings.Trim(d.title+"\n"+d.text, "\n")
}

// ask is Env.Confirm; safe from any goroutine (the quit question of the
// split comes on the RPC event goroutine). Confirmations queue, as the
// agents' consent requests do: one asked while another is open shows
// after it, and each gets its answer; before, the newer one replaced
// the open one, whose onOK then never ran. The same question asked again
// while it waits (退出 chosen twice) is asked once. onOK runs on the UI
// thread.
func (s *Shell) ask(title, body, okLabel string, danger bool, onOK func()) {
	s.askReq(&confirmReq{title: title, body: body, ok: okLabel, danger: danger, onOK: onOK})
}

// askNamed is Env.AskNamed.
func (s *Shell) askNamed(title, name, body, okLabel string, onOK func()) {
	s.askReq(&confirmReq{title: title, name: name, body: body, ok: okLabel, onOK: onOK})
}

// askDiscard is Env.AskDiscard.
func (s *Shell) askDiscard(title, body string, onDiscard func()) {
	s.askReq(&confirmReq{title: title, body: body, onOK: onDiscard, discard: true})
}

func (s *Shell) askReq(req *confirmReq) {
	s.mu.Lock()
	s.askLocked(req)
	s.mu.Unlock()
	s.Redraw()
}

// askLocked queues req; s.mu is held.
func (s *Shell) askLocked(req *confirmReq) {
	for _, q := range s.asked {
		if q.same(req) {
			q.first = q.first || req.first
			return
		}
	}
	s.asked = append(s.asked, req)
}

func (r *confirmReq) same(o *confirmReq) bool { return r.once != "" && r.once == o.once }

// takeAsked moves what ask queued to the confirmations the UI thread
// shows, dropping a question that already waits there. closing is that the
// window is being closed (Closing), which the user may be asked about.
func (s *Shell) takeAsked() (closing bool) {
	s.mu.Lock()
	asked := s.asked
	closing = s.closeAsk != nil || s.closeThen != nil
	s.asked = nil
	s.mu.Unlock()
	for _, req := range asked {
		i := slices.IndexFunc(s.confirms, req.same)
		switch {
		case i < 0 && !req.first:
			s.confirms = append(s.confirms, req)
		case i < 0:
			s.confirms = slices.Insert(s.confirms, 0, req)
		case i > 0 && req.first:
			q := s.confirms[i]
			s.confirms = slices.Insert(slices.Delete(s.confirms, i, i+1), 0, q)
		}
	}
	if closing { // rather than quit: AskQuit has it be neither
		s.confirms = slices.DeleteFunc(s.confirms, func(q *confirmReq) bool { return q.once == onceQuit })
	}
	return closing
}

// confirmDialog draws the oldest confirmation waiting, but for the one before
// quitting (leaveDialog, which is built after it).
func (s *Shell) confirmDialog(c *ui.Context) {
	if closing := s.takeAsked(); closing || len(s.confirms) > 0 {
		// The focus goes back to what had it as an overlay came. One question may
		// follow another, whose buttons are gone by then: this one stays for all.
		ui.Overlay(c, func() { ui.Box(c.Key("asked")).Absolute().IgnoreInput(true).AccessHidden(true) })
	}
	if len(s.confirms) > 0 && s.confirms[0].once != onceQuit {
		s.confirmFirst(c)
	}
}

// leaveDialog draws what is asked as the user closes the window, or quits. Build
// it after the other dialogs, but for consentDialog: whatever is open, or comes
// up meanwhile, the user has just said to leave, and sees what that needs.
func (s *Shell) leaveDialog(c *ui.Context) {
	if s.closeDialog(c) {
		return
	}
	if len(s.confirms) > 0 && s.confirms[0].once == onceQuit {
		s.confirmFirst(c)
	}
}

func (s *Shell) confirmFirst(c *ui.Context) {
	cf := s.confirms[0]
	if s.confirm != cf {
		s.confirm, s.confirmOpen = cf, true // the next of the queue comes up
	}
	// A dangerous action is red, and Enter is 取消 (docs/design.md §6.4).
	// A key of its own has each start anew, with the focus on 取消.
	o := env.AlertOptions{Title: cf.title, Name: cf.name, Body: cf.body, OK: cf.ok, Danger: cf.danger}
	if cf.discard {
		o = env.DiscardAlert(cf.title, cf.body)
	}
	ok := env.Alert(c.Key(cf), &s.confirmOpen, o)
	if !ok && s.confirmOpen {
		return
	}
	s.confirms = s.confirms[1:]
	s.confirm = nil
	if len(s.confirms) > 0 {
		s.Redraw()
	}
	if ok && cf.onOK != nil {
		cf.onOK()
	}
}

// AskQuit shows the quit confirmation; quit runs on the UI thread if the
// user agrees, once the deletions waiting are done, undoWait at most: the
// service that carries them out may go before the window. It takes the place of
// the question about closing the window, and what was to follow an answer to it.
func (s *Shell) AskQuit(quit func()) {
	req := &confirmReq{title: i18n.T("退出后将关闭系统代理"), body: i18n.T("内核也会停止。"), ok: i18n.T("退出"), once: onceQuit, onOK: func() {
		s.env.FlushUndo()
		s.goDo(func() {
			s.env.WaitUndo(undoWait)
			s.runThen(nil, func(error) { quit() })
		})
	}}
	s.mu.Lock()
	req.first = s.closeAsk != nil || s.closeThen != nil || s.closeQuits
	s.closeAsk, s.closeThen, s.closeQuits = nil, nil, false
	s.askLocked(req)
	s.mu.Unlock()
	s.Redraw()
}

// errorToast shows an error toast with a short first line and 「查看详情」
// opening the full text (docs/design.md §6.5).
func (s *Shell) errorToast(msg, detail string) {
	short, full := splitError(msg)
	if detail != "" {
		full = strings.TrimSpace(msg + "\n\n" + detail)
	}
	s.toast(env.Note{Level: env.Attention, Title: short, Action: i18n.T("查看详情"), OnAction: func() { s.showDetail("", full) }})
}

// splitError returns the toast line of an error message and the full text:
// the first line, cut at the first sentence end once it gets long.
func splitError(msg string) (short, full string) {
	full = strings.TrimSpace(msg)
	short = full
	if i := strings.IndexAny(short, "\n\r"); i >= 0 {
		short = strings.TrimSpace(short[:i])
	}
	const limit = 64
	if r := []rune(short); len(r) > limit {
		cut := -1
		for i, c := range r[:limit] {
			if i >= 16 && (c == '。' || c == '：' || c == '，' || c == '；' || c == '.' || c == ':') {
				cut = i
			}
		}
		if cut > 0 {
			short = string(r[:cut]) + "…"
		} else {
			short = string(r[:limit]) + "…"
		}
	}
	return short, full
}

// detailTitleRoom is how long a line may be to show whole in the two lines of a
// title on the narrowest phone, in the width of its letters: a Chinese
// character takes two. Enlarged text leaves room for less.
const detailTitleRoom = 40

// detailParts is the title of the error detail of text and what it shows under
// it. A first line that fits in room is the title and is not said again. A
// longer one stays whole under its title, which is what it says before its
// first colon, 「更新失败」, or else the toast's line.
func detailParts(text string, room int) (title, body string) {
	short, full := splitError(text)
	line, rest, _ := strings.Cut(full, "\n")
	line = strings.TrimSpace(line)
	if titleWidth(line) <= room {
		return line, strings.TrimSpace(rest)
	}
	if head := beforeColon(line); head != "" && titleWidth(head) <= room {
		return head, full
	}
	return short, full
}

func titleWidth(s string) (n int) {
	for _, r := range s {
		n++
		if r >= 0x2e80 { // the scripts of East Asia and their marks
			n++
		}
	}
	return n
}

// beforeColon is line up to its first 「：」 or ": " that is not within quotes,
// "" without one. The colons of an address, a port or a time have no space
// after them.
func beforeColon(line string) string {
	depth, quoted := 0, false
	for i, r := range line {
		switch r {
		case '「', '“', '（', '(':
			depth++
		case '」', '”', '）', ')':
			depth--
		case '"':
			quoted = !quoted
		case '：', ':':
			if depth <= 0 && !quoted && (r == '：' || strings.HasPrefix(line[i:], ": ")) {
				return strings.TrimSpace(line[:i])
			}
		}
	}
	return ""
}

// dialogFooter draws a dialog's buttons at the right end. On a phone a row
// too narrow for them (three English labels at 360 pt) wraps, where they
// ran off the dialog.
func (s *Shell) dialogFooter(c *ui.Context, buttons func()) {
	if !env.PhoneUI || !s.env.Phone {
		buttons()
		return
	}
	ui.Row(c).Gap(8).Wrap().Justify(ui.End).AlignItems(ui.Center).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(buttons)
}

// showDetail opens the detail dialog, called title, or, without one, what text
// begins with; safe from any goroutine.
func (s *Shell) showDetail(title, text string) {
	s.post(func() {
		s.detail = &detailReq{title: title, text: text}
		s.detailOpen = true
	})
}

// dialogs draws the confirmation, the invalid-config alert, the update
// notes dialog and the recovery dialog.
func (s *Shell) dialogs(c *ui.Context, st model.Status) {
	tk, k := env.Tokens(c), s.env.Kit
	s.feedbackDialogs(c) // under the question that 发送 may lead to
	s.confirmDialog(c)
	// Both are to look at: a × closes them, and 复制 is an icon beside it.
	if s.detail != nil {
		d := s.detail
		title, body := d.parts(int(detailTitleRoom / env.TextScale(c)))
		env.Dialog(c, &s.detailOpen, env.DialogOptions{
			Title: title, Width: env.DialogWideWidth, Expanded: &s.detailBig,
			Icon: func() { ui.Box(c).TextColor(tk.Bad).Children(func() { k.Icon(c, "warn", 18) }) },
			Copy: d.whole,
		}, func() {
			if body != "" {
				env.LongText(c, body, false).Grow(1)
			}
		}, nil)
		if !s.detailOpen {
			s.detail = nil
		}
	}
	if s.invalid != nil {
		n := s.invalid
		o := env.DialogOptions{
			Title: n.Title, Width: env.DialogWideWidth, Expanded: &s.invalidBig,
			Icon: func() { ui.Box(c).TextColor(tk.Warn).Children(func() { k.Icon(c, "warn", 18) }) },
		}
		if n.Raw != "" {
			o.Copy = func() string { return n.Raw }
		}
		env.Dialog(c, &s.invalidOpen, o, func() {
			env.Text(c, env.TextBody, s.invalidBody(n)).Shrink(0)
			if n.Raw != "" {
				// A validation error can run to many lines (one per bad
				// proxy or rule): it scrolls.
				env.LongText(c, n.Raw, true).Grow(1)
			}
		}, nil)
		if !s.invalidOpen {
			s.invalid = nil
		}
	}
	s.updateDialog(c)
	// The prompt follows the status: it is up while the question is open
	// (whether or not a notice announced it, and again after an answer
	// that failed: this dialog is the only place that answers it) and
	// goes when it was answered elsewhere (ctl, a new service process
	// that took over the core). It hides while an answer is applied.
	// Nor does it cover a question of ours that an answer led to.
	if !s.recoveryBusy {
		// iOS and Android have no system proxy to recover (docs/phone-ui.md).
		s.recovery = st.PendingRecovery && !s.opts.Mobile && len(s.confirms) == 0
	}
	if s.recovery {
		answered := false
		resolve := func(off bool) {
			answered = true
			s.recovery = false
			failed := func(err error) {
				s.env.Failed(i18n.T("系统代理没有恢复"), err)
			}
			if !off {
				s.env.KeepSystemProxy(func(on bool) { s.recoveryBusy = on }, failed)
				return
			}
			s.recoveryBusy = true
			s.runThen(func() error { return s.api.ResolveRecovery(true) }, func(err error) {
				s.recoveryBusy = false
				failed(err)
			})
		}
		port := st.MixedPort
		if port == 0 {
			port = 7890
		}
		if env.Alert(c, &s.recovery, env.AlertOptions{
			Title:  i18n.T("系统代理未恢复"),
			Body:   i18n.Tf("上次未正常退出，系统代理仍指向 127.0.0.1:%d，部分应用可能无法联网。", port),
			OK:     i18n.T("恢复为关闭"),
			Cancel: i18n.T("保持开启并启动内核"), OnCancel: func() { resolve(false) },
		}) {
			resolve(true)
		}
		if !answered {
			// Escape or a click outside does not answer it: the system
			// proxy would stay pointed at a port nothing listens on, with
			// no other place in the window to fix it. It stays up until
			// one of the two is chosen (or it is answered elsewhere).
			s.recovery = true
		}
	}
}

// invalidBody words the invalid-config message with the subscription names.
func (s *Shell) invalidBody(n *app.Notice) string {
	var bad, cur string
	for _, sub := range s.api.Subscriptions() {
		if sub.ID == n.Subject {
			bad = sub.Name
		}
		if sub.Current {
			cur = sub.Name
		}
	}
	switch {
	case bad != "" && bad == cur:
		// An update of the current subscription failed validation.
		return i18n.Tf("「%s」更新后的配置未通过校验，已继续使用上次的配置。", bad)
	case bad != "" && cur != "":
		return i18n.Tf("「%s」的配置未通过校验，已继续使用「%s」。", bad, cur)
	case bad != "":
		return i18n.Tf("「%s」的配置未通过校验，当前配置保持不变。", bad)
	default:
		return i18n.T("配置未通过校验，当前配置保持不变。")
	}
}
