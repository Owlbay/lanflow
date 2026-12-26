package env

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// What the window does about links and passwords that cannot be read
// (API.Unreadable, specs/permission-on-use §3.1): while the keychain only has
// to be allowed, a click that needs one of them asks for that and goes on
// (WithKey, Reading); once the key is lost, KeyBanner says what is to be
// entered again.

// KeyWork is what the user clicked for that may need the keychain.
type KeyWork struct {
	Name string       // PermissionWork.Name; "" is one of its own
	Do   func() error // PermissionWork.Do
	Busy func(on bool)
	OK   string // what is notified of a success, "" for nothing
	// Failed is the title of a failure (Env.Failed); "": its text is the title,
	// as Run has it.
	Failed string
	// Done has the outcome, unless it is a refusal; nil: it is notified, with OK
	// and Failed.
	Done func(err error)
	// Refused has a refusal, for a page that shows it: again is the same click.
	// nil: it is notified, with 重试.
	Refused func(err error, again func())
}

// WithKey does w, and has the user asked about the keychain where that is
// what it takes. Another permission it lacks is an error as any. On the UI
// thread.
func (e *Env) WithKey(w KeyWork) {
	if w.Name == "" {
		e.permissions.works++
		w.Name = "key:" + strconv.Itoa(e.permissions.works)
	}
	var other error
	do := func() error {
		other = nil
		err := w.Do()
		if _, lacks := app.AuthNeeded(err); lacks && !NeedsKeychain(err) {
			other = err
			return nil
		}
		return err
	}
	e.WithPermission(PermissionWork{Name: w.Name, Do: do, Busy: w.Busy, Done: func(err error) {
		if err == nil {
			err = other
		}
		again := func() { e.WithKey(w) }
		switch {
		case NeedsKeychain(err) && w.Refused != nil:
			w.Refused(err, again)
		case NeedsKeychain(err):
			e.NoteRefused(w.Name, err, again)
		case w.Done != nil:
			w.Done(err)
		case err != nil:
			e.Failed(w.Failed, err)
		case w.OK != "":
			e.Toast(w.OK, false)
		}
	}})
}

// AsksFirst reports whether err is that the user is to be asked, and nothing
// was done: WithKey, Run and Try do so, and then the same again.
func AsksFirst(err error) bool {
	_, newKey := app.NewKeyNeeded(err)
	return newKey || NeedsKeychain(err)
}

// AskAgain has the user asked for job, which ended with err (AsksFirst), and
// does it again then; ok is Run's. On the UI thread.
func (e *Env) AskAgain(err error, job func() error, ok string) {
	e.askAgain(err, KeyWork{OK: ok, Do: job})
}

// askAgain is AskAgain for the job w.
func (e *Env) askAgain(err error, w KeyWork) {
	job := w.Do
	w.Do = func() error {
		if was := err; was != nil {
			err = nil
			return was
		}
		return job()
	}
	e.WithKey(w)
}

// Reading does then, which needs what locked tells of: at once when that can be
// read, or once the keychain is given where that is all it takes. Where it is
// lost, lost is done instead; nil: the user is told, with the way to enter it
// again. On the UI thread.
func (e *Env) Reading(name string, locked func(u model.Unreadable) bool, then, lost func()) {
	done := func(err error) {
		switch u := e.API.Unreadable(); {
		case u.Count() == 0 || !locked(u):
			then()
		case !u.ToEnter():
			e.Failed(i18n.T("没能读取钥匙串"), err)
		case lost != nil:
			lost()
		default:
			e.noteLost(u)
		}
	}
	waits := func() bool {
		u := e.API.Unreadable()
		return u.Reason == model.UnreadableWaiting && locked(u)
	}
	if !waits() {
		done(nil)
		return
	}
	e.WithKey(KeyWork{Name: name, Do: func() error {
		if !waits() { // the service has opened everything before it tells of a yes
			return nil
		}
		st, _ := e.permission(perm.Keychain)
		return &app.AuthError{Permission: perm.Keychain, State: st.State}
	}, Done: done})
}

// UnlockKeychain has the user asked about the keychain, for the button beside a
// value that waits for it.
func (e *Env) UnlockKeychain() {
	e.Reading("keychain", func(model.Unreadable) bool { return true }, func() {}, func() {})
}

// UnlockLabel is that button: 重试 only once the user has turned it down.
func (e *Env) UnlockLabel() string {
	if st, _ := e.permission(perm.Keychain); turnedDown(st.State) || st.State == perm.Blocked {
		return i18n.T("重试")
	}
	return i18n.T("继续|授权")
}

func turnedDown(st perm.State) bool { return st == perm.Denied || st == perm.Dismissed }

// RefusedText says in a dialog that the keychain was not allowed; its button
// tries again.
func (e *Env) RefusedText(err error) string {
	if need, ok := app.AuthNeeded(err); ok && need.State == perm.Blocked && e.Mac {
		return i18n.T("macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。")
	}
	title, _ := app.PermissionText(perm.Keychain)
	return title
}

// Refusals is what the keychain kept from being done and 重试 does again: all
// that one answer of the user's was for, and of an earlier answer nothing any
// more, which another click has taken the place of.
type Refusals struct{ works []refusedWork }

type refusedWork struct {
	name  string
	by    *app.AuthError // the answer
	quiet bool           // nobody was asked: not a click, but what an earlier one left to be done
	again func()
}

// Add has again done with the others, for what is called name
// (PermissionWork.Name), which err kept from it. While the system does not ask,
// each click has an answer of its own, and all are kept.
func (r *Refusals) Add(name string, err error, again func()) { r.add(name, err, again, false) }

func (r *Refusals) add(name string, err error, again func(), quiet bool) {
	by, _ := app.AuthNeeded(err)
	over := !quiet && (by == nil || by.State != perm.Blocked)
	r.works = append(slices.DeleteFunc(slices.Clone(r.works), func(w refusedWork) bool {
		return w.name == name || over && !w.quiet && w.by != by
	}), refusedWork{name, by, quiet, again})
}

// Any reports whether there is something to do again.
func (r *Refusals) Any() bool { return len(r.works) > 0 }

// Forget is that nothing of it is to be done.
func (r *Refusals) Forget() { r.works = nil }

// Retry does it all again, once: what was clicked for may be gone by the next
// time.
func (r *Refusals) Retry() {
	all := r.works
	r.works = nil
	for _, w := range all {
		w.again()
	}
}

// NoteRefused notifies that err kept again from being done, for what is called
// name (Refusals), as long as the notification shows. What is asked about once is
// all of it.
func (e *Env) NoteRefused(name string, err error, again func()) {
	e.noteRefused(name, err, again, false)
}

func (e *Env) noteRefused(name string, err error, again func(), quiet bool) {
	title, _ := app.PermissionText(perm.Keychain)
	if e.Notify == nil {
		e.Toast(title, true)
		return
	}
	refused := &e.permissions.refused
	refused.add(name, err, again, quiet)
	n := Note{Level: Attention, Title: title, Action: i18n.T("重试"), OnClose: refused.Forget}
	all, blocked := *refused, false // closing may come first
	if text := e.RefusedText(err); text != title {
		n.Detail, blocked = text, true
	}
	n.OnAction = func() {
		if blocked {
			e.RecheckPermissions()
		}
		all.Retry()
	}
	e.Notify(n)
}

// noteLost notifies that what the user clicked for is among u, which is to be
// entered again.
func (e *Env) noteLost(u model.Unreadable) {
	if e.Notify == nil {
		e.Toast(app.UnreadableText(u.Reason)+"\n"+toEnter(u), true)
		return
	}
	e.Notify(Note{Level: Attention, Title: app.UnreadableText(u.Reason), Detail: toEnter(u), Action: i18n.T("重新填写…"),
		OnAction: func() { e.Navigate(Subs, EnterAgain) }})
}

// askNewKey asks whether to give the lost key up, with the old backups that
// only it opens, and does w with a new one upon a yes.
func (e *Env) askNewKey(w PermissionWork, lost *app.NewKeyError) {
	do := w.Do
	w.Do = func() error {
		if err := e.API.NewLocalKey(); err != nil {
			return err
		}
		return do()
	}
	e.Confirm(i18n.T("新建加密密钥？"), i18n.Tn(lost.Backups, "原来的密钥读不出来了。%d 份旧备份用它加密，新建后仍打不开，文件会保留。", lost.Backups),
		i18n.T("新建"), false, func() { e.WithPermission(w) })
}

// KeyBanner is the banner over the subscriptions while something cannot be
// read. again is what was clicked last and turned down, nil for none, and enter
// opens the list of what is to be entered again. It stays while what was entered
// since is not encrypted, for want of a yes to a new key.
func (e *Env) KeyBanner(c *ui.Context, place BannerPlace, again, enter func()) {
	u := e.API.Unreadable()
	if u.ToEnter() {
		NoteBannerSlot(c, true, place, "error", app.UnreadableText(u.Reason), toEnter(u), func() {
			NoteButton(c.Key("enter"), Btn{Kind: Secondary, Label: i18n.T("重新填写…"), OnClick: enter})
		})
		return
	}
	if u.Backups > 0 {
		BannerSlot(c, true, place, "warn", i18n.T("本机的链接和密码没有加密。"), func() {
			NoteButton(c.Key("seal"), Btn{Kind: Secondary, Label: i18n.T("加密…"), OnClick: func() {
				e.AskAgain(&app.NewKeyError{Backups: u.Backups}, func() error { return nil }, "")
			}})
		})
		return
	}
	n := e.updatesNote(again)
	BannerSlot(c, u.Reason != "" && len(u.Links)+len(u.Aggregates) > 0, place, "warn", n.Text, func() { noteButton(c, n) })
}

// KeyButton is the button of a banner about one value that cannot be read: it
// has the keychain asked about, or once the key is lost, enter opens where the
// value is entered; nil where that is beside the banner.
func (e *Env) KeyButton(c *ui.Context, enter func()) {
	switch u := e.API.Unreadable(); {
	case !u.ToEnter():
		noteButton(c, e.updatesNote(nil))
	case enter != nil:
		NoteButton(c.Key("enter"), Btn{Kind: Secondary, Label: i18n.T("重新填写…"), OnClick: enter})
	}
}

func noteButton(c *ui.Context, n PermissionNote) {
	NoteButton(c.Key("ask"), Btn{Kind: Secondary, Label: n.Button, Busy: n.Busy, OnClick: n.OnTap}).Description(n.Text)
}

// updatesNote is how the keychain stands, for the subscriptions that cannot be
// updated without.
func (e *Env) updatesNote(again func()) PermissionNote {
	if again == nil {
		again = e.UnlockKeychain
	}
	st, _ := e.permission(perm.Keychain)
	title, _ := app.PermissionText(perm.Keychain)
	text := i18n.Tf("%s，订阅暂停更新。", title)
	if e.Mac && !turnedDown(st.State) {
		text = i18n.T("Lanflow 更新后要重新授权钥匙串。订阅暂停更新。")
		if e.API.Status().Core == model.CoreRunning {
			text = i18n.T("Lanflow 更新后要重新授权钥匙串。订阅暂停更新，代理照常运行。")
		}
	}
	n := e.PermissionNote(PermissionUse{ID: perm.Keychain, Impact: text, Ask: again})
	switch {
	case n.Waiting:
	case st.State == perm.Blocked:
		n.OnTap = func() { e.RecheckPermissions(); again() }
	case n.Button == "" || st.Problem == "" && !n.Missing: // not said to be missing yet
		n.Text, n.Button, n.OnTap = text, e.UnlockLabel(), again
	}
	return n
}

// toEnter says what of u is to be entered again: 「2 个订阅链接和 1 个节点密码要
// 重新填写。」 The sources of an aggregate subscription cannot be.
func toEnter(u model.Unreadable) string {
	var parts, says []string
	if u.Auth {
		parts = append(parts, i18n.T("代理认证"))
	}
	if n := len(u.Links); n > 0 {
		parts = append(parts, i18n.Tn(n, "%d 个订阅链接", n))
	}
	if n := len(u.Nodes); n > 0 {
		parts = append(parts, i18n.Tn(n, "%d 个节点密码", n))
	}
	if n := len(u.Passwords); n > 0 && len(parts) > 0 {
		parts = append(parts, i18n.Tn(n, "%d 个其他密码", n))
	} else if n > 0 {
		names := make([]string, n)
		for i, id := range u.Passwords {
			names[i], _ = LostPassword(id)
		}
		parts = []string{strings.Join(names, i18n.T("、"))}
	}
	if last := len(parts) - 1; last > 0 {
		parts = []string{i18n.Tf("%s和 %s", strings.Join(parts[:last], i18n.T("、")), parts[last])}
	}
	if len(parts) > 0 {
		says = append(says, i18n.Tf("%s要重新填写。", parts[0]))
	}
	if n := len(u.Aggregates); n > 0 {
		says = append(says, i18n.Tn(n, "%d 个聚合订阅要重新创建。", n))
	}
	return strings.Join(says, "\n")
}

// LostPassword returns what the password id of model.Unreadable.Passwords is
// called, and the Settings arg of the row where it is entered.
func LostPassword(id string) (name, at string) {
	switch id {
	case model.UnreadableWebDAV:
		return i18n.T("WebDAV 密码"), "sync#" + i18n.T("WebDAV 网盘")
	case model.UnreadableTailscale:
		return "Tailscale Auth key", "tun#" + i18n.T("内置 Tailscale")
	case model.UnreadableFeedback:
		return i18n.T("反馈上报的访问令牌"), "about#" + i18n.T("反馈上报")
	}
	return id, ""
}

// EnterAgain is the Subs arg that opens the list of what is to be entered again.
const EnterAgain = "enter-again"

// EditNodeArg is the Proxies arg that opens the editor of the manual node id.
func EditNodeArg(id string) string { return editNodeArg + id }

// EditNode returns the node that arg is EditNodeArg of.
func EditNode(arg string) (id string, ok bool) { return strings.CutPrefix(arg, editNodeArg) }

const editNodeArg = "edit-node:"
